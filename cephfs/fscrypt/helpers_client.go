package fscrypt

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/cephfs/session"
	"github.com/testcontainers/testcontainers-go"
)

var (
	//go:embed mount_with_kernel.py
	mountWithKernelProgram string
	//go:embed unmount.py
	unmountProgram string
)

// mountPoint is where each client has the root of the filesystem.
const mountPoint = "/mnt/cephfs"

// client is a container with a CephX identity and a mount of its own.
type client struct {
	lab       *harness.Lab
	path      string
	name      string
	container testcontainers.Container
	identity  *ceph.ClientConfig
	host      host
	// release is the one of the cluster, and ceph-fuse has the same one.
	release string
	// reference tells whether the established answers are required. See isReference.
	reference bool
	mounted   bool
	fuse      *fuseProcess
	// outstanding is a ceph-fuse process whose call had not returned while the container
	// still ran. It is stopped again after the end of the container.
	outstanding *fuseProcess
}

// startClient starts a container that can mount the filesystem over path if it is
// privileged. The cleanup unmounts what is still mounted, stops ceph-fuse and removes the
// container. Each step has a bound of its own, so that a slow one leaves time for the next.
func startClient(lab *harness.Lab, path, name string, privileged bool) *client {
	lab.T.Helper()
	// ceph-fuse sets a policy through the virtual xattrs ceph.fscrypt.auth and
	// ceph.fscrypt.file, and the second one becomes a synchronous setattr request. The MDS of
	// 21.2.0 answers a setattr request that changes an fscrypt field with EACCES unless the
	// MDS caps of the session are "allow *". The kernel client applies the policy under its
	// exclusive auth caps and flushes it with them, so "allow rws" is enough for it.
	mds := "allow rws"
	if path == fusePath {
		mds = "allow *"
	}
	identity, err := lab.Cluster.CreateClient(lab.Ctx, "fscrypt-"+path+"-"+name, ceph.ClientCaps{
		Mon: "allow r", MDS: mds, OSD: "allow rw tag cephfs data=" + lab.FS.FilesystemName,
	})
	if err != nil {
		lab.T.Fatal(err)
	}
	options := []testcontainers.ContainerCustomizer{identity.WithIdentity(), ceph.WithIdleEntrypoint()}
	if privileged {
		options = append(options, mountPrivileges(testcontainers.WithHostConfigModifier, path))
	}
	c := &client{lab: lab, path: path, name: name, identity: identity}
	// Registered before the cleanup of the container, so it runs after the container is gone.
	lab.T.Cleanup(func() {
		if c.outstanding == nil {
			return
		}
		if err := c.outstanding.stop(time.Minute); err != nil {
			lab.T.Errorf("ceph-fuse of client %s after the end of its container: %v", name, err)
		}
	})
	c.container, err = testcontainers.Run(lab.Ctx, lab.Image, options...)
	testcontainers.CleanupContainer(lab.T, c.container)
	if err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Cleanup(c.cleanUp)
	c.host = harness.Decode[host](lab.T, c.python(checkHostProgram))
	return c
}

// cleanUp is the cleanup of a client that the test did not unmount.
func (c *client) cleanUp() {
	if c.mounted {
		if err := c.detach(); err != nil {
			c.lab.T.Errorf("cleanup of client %s: %v", c.name, err)
		}
	}
	if c.fuse != nil {
		err := c.fuse.stop(time.Minute)
		if errors.Is(err, errFuseOutstanding) {
			c.outstanding = c.fuse
		}
		if err != nil {
			c.lab.T.Errorf("ceph-fuse of client %s: %v", c.name, err)
		}
	}
}

// requireRefusedWithoutPrivileges requires that a container without the options for a mount
// lacks something for it.
func requireRefusedWithoutPrivileges(lab *harness.Lab, path string) {
	lab.T.Helper()
	err := startClient(lab, path, "unprivileged", false).host.refusal(path)
	if err == nil {
		lab.T.Fatalf("control not established: a container without privileges has everything for a mount over %s", path)
	}
	lab.T.Logf("container without privileges: %v", err)
}

// mountClient starts a client and mounts the filesystem in it.
func mountClient(lab *harness.Lab, path, name string) *client {
	lab.T.Helper()
	c := startClient(lab, path, name, true)
	if err := c.host.refusal(path); err != nil {
		lab.T.Fatalf("no CephFS mount over %s: %v", path, err)
	}
	c.release = binaryRelease(lab, lab.Client, "ceph")
	if path == fusePath {
		if fuse := binaryRelease(lab, c.container, "ceph-fuse"); fuse != c.release {
			lab.T.Fatalf("ceph-fuse %s differs from the cluster %s", fuse, c.release)
		}
	}
	c.reference = c.host.isReference(c.release)
	lab.T.Logf("%s client %s %s on Linux %s %s, established answers required: %t", path, name, c.release, c.host.Kernel, c.host.Machine, c.reference)
	c.mount()
	return c
}

func binaryRelease(lab *harness.Lab, container testcontainers.Container, binary string) string {
	lab.T.Helper()
	words := strings.Fields(lab.ExecIn(container, binary, "--version"))
	if len(words) < 3 || words[0] != "ceph" || words[1] != "version" {
		lab.T.Fatalf("%s --version: %q", binary, words)
	}
	return words[2]
}

func (c *client) python(program string, args ...string) string {
	c.lab.T.Helper()
	return c.lab.ExecIn(c.container, append([]string{"python3", "-c", program}, args...)...)
}

// at returns the path of a directory of this case in the mount. The kernel client and
// ceph-fuse have directories of their own.
func (c *client) at(directory string) string {
	return mountPoint + "/fscrypt-" + c.path + "/" + directory
}

func (c *client) makeDirectories(directories ...string) {
	c.lab.T.Helper()
	for _, directory := range directories {
		c.lab.ExecIn(c.container, "mkdir", "-p", c.at(directory))
	}
}

func (c *client) takeSnapshot(directory, name string) {
	c.lab.T.Helper()
	c.lab.ExecIn(c.container, "mkdir", c.at(directory)+"/.snap/"+name)
}

func (c *client) removeSnapshot(directory, name string) {
	c.lab.T.Helper()
	c.lab.ExecIn(c.container, "rmdir", c.at(directory)+"/.snap/"+name)
}

// mount mounts the root of the filesystem and waits until it is in the mount table of the
// container.
func (c *client) mount() {
	c.lab.T.Helper()
	fstype := "ceph"
	if c.path == kernelPath {
		mounted := harness.Decode[answer](c.lab.T, c.python(mountWithKernelProgram, c.identity.User(), c.lab.FS.FilesystemName, mountPoint))
		if mounted.Errno != 0 {
			c.lab.T.Fatalf("kernel mount by client %s: errno %d, with CAP_SYS_ADMIN %t and the security label %q", c.name, mounted.Errno, c.host.CapSysAdmin, c.host.Label)
		}
	} else {
		fstype = "fuse.ceph-fuse"
		c.lab.ExecIn(c.container, "mkdir", "-p", mountPoint)
		c.fuse = c.startFuse()
	}
	c.mounted = true
	seen, err := harness.Poll(c.lab.Ctx, 2*time.Minute, 30*time.Second, 500*time.Millisecond, func(ctx context.Context) ([][]string, bool, error) {
		if c.fuse != nil {
			select {
			case <-c.fuse.done:
				return nil, false, fmt.Errorf("ceph-fuse ended: exit=%d err=%v stderr=%.2048s", c.fuse.result.ExitCode, c.fuse.err, c.fuse.result.Stderr)
			default:
			}
		}
		mounts, err := c.mounts(ctx)
		return mounts, slices.ContainsFunc(mounts, func(m []string) bool { return m[0] == mountPoint && m[1] == fstype }), err
	})
	if err != nil {
		c.lab.T.Fatalf("no %s mount of client %s in the mount table: %v: %v", c.path, c.name, seen.Value, err)
	}
}

// mounts returns mount point and filesystem type of what is mounted at the mount point.
func (c *client) mounts(ctx context.Context) ([][]string, error) {
	code, out, err := harness.ExecCombined(ctx, c.container, "cat", "/proc/mounts")
	if err != nil || code != 0 {
		return nil, fmt.Errorf("read the mount table: exit %d: %v: %.1024s", code, err, out)
	}
	var mounts [][]string
	for line := range strings.Lines(string(out)) {
		if fields := strings.Fields(line); len(fields) > 2 && strings.HasPrefix(fields[1], mountPoint) {
			mounts = append(mounts, fields[1:3])
		}
	}
	return mounts, nil
}

// unmount unmounts the filesystem and waits until the mount table, ceph-fuse and the MDS have
// let go of the mount.
func (c *client) unmount() {
	c.lab.T.Helper()
	unmounted := harness.Decode[answer](c.lab.T, c.python(unmountProgram, mountPoint, "0"))
	if unmounted.Errno != 0 {
		c.lab.T.Fatalf("unmount of client %s: errno %d", c.name, unmounted.Errno)
	}
	if c.fuse != nil {
		select {
		case <-c.fuse.done:
		case <-time.After(time.Minute):
			c.lab.T.Fatalf("ceph-fuse of client %s still runs after the unmount", c.name)
		}
		if c.fuse.err != nil || c.fuse.result.ExitCode != 0 {
			c.lab.T.Fatalf("ceph-fuse of client %s after the unmount: exit=%d err=%v", c.name, c.fuse.result.ExitCode, c.fuse.err)
		}
		c.fuse = nil
	}
	c.mounted = false
	if mounts, err := c.mounts(c.lab.Ctx); err != nil || len(mounts) != 0 {
		c.lab.T.Fatalf("client %s still has the mounts %v: %v", c.name, mounts, err)
	}
	seen, err := harness.Poll(c.lab.Ctx, 2*time.Minute, 30*time.Second, time.Second, func(ctx context.Context) ([]session.Session, bool, error) {
		sessions, err := session.List(ctx, c.lab.FS)
		own := slices.DeleteFunc(sessions, func(s session.Session) bool { return s.EntityID != c.identity.User() })
		return own, err == nil && len(own) == 0, err
	})
	if err != nil {
		c.lab.T.Fatalf("the MDS still has the sessions %+v of client %s: %v", seen.Value, c.name, err)
	}
}

// detach unmounts lazily (MNT_DETACH) after a failure, with a bound of its own.
func (c *client) detach() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	code, out, err := harness.ExecCombined(ctx, c.container, "python3", "-c", unmountProgram, mountPoint, "2")
	if err != nil || code != 0 {
		return fmt.Errorf("unmount.py: exit %d: %v: %.1024s", code, err, out)
	}
	return detachError(string(out))
}

// detachError reads the answer of unmount.py, which is the last line of its output. The
// detach is complete if nothing is mounted afterwards and umount2 either succeeded or
// answered EINVAL, which means that nothing was mounted before either.
func detachError(output string) error {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	var got struct {
		Errno  *int        `json:"errno"`
		Mounts *[][]string `json:"mounts"`
	}
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &got); err != nil || got.Errno == nil || got.Mounts == nil {
		return fmt.Errorf("unmount.py printed no complete answer: %v: %.1024s", err, output)
	}
	if len(*got.Mounts) != 0 {
		return fmt.Errorf("errno %d, still mounted: %v", *got.Errno, *got.Mounts)
	}
	if *got.Errno != 0 && *got.Errno != errnoEINVAL {
		return fmt.Errorf("errno %d", *got.Errno)
	}
	return nil
}

// fuseProcess is one ceph-fuse process, which a goroutine runs in the foreground. The
// goroutine assigns result and err and then closes done. Nothing reads them before that.
type fuseProcess struct {
	cancel context.CancelFunc
	done   chan struct{}
	result ceph.NativeCommandResult
	err    error
}

func (c *client) startFuse() *fuseProcess {
	ctx, cancel := context.WithCancel(c.lab.Ctx)
	process := &fuseProcess{cancel: cancel, done: make(chan struct{})}
	argv := []string{"ceph-fuse", "-f", "--id", c.identity.User(), "--client_fs", c.lab.FS.FilesystemName, "--client_mount_timeout", "30", "-r", "/", mountPoint}
	go func() {
		defer close(process.done)
		process.result, process.err = c.lab.Cluster.RunNativeCommand(ctx, c.container, ceph.NativeCommand{
			Argv: argv, Timeout: 20 * time.Minute, MaxStdout: 64 << 10, MaxStderr: 256 << 10, Label: "ceph-fuse",
		})
	}()
	return process
}

// errFuseOutstanding reports a ceph-fuse call that has not returned yet.
var errFuseOutstanding = errors.New("the ceph-fuse call has not returned")

// stop cancels the ceph-fuse call and waits for its goroutine. Only then it reads the error of
// the call, and it stops a process that the call could not confirm as stopped. Each of the two
// steps takes at most wait. After errFuseOutstanding the result is not read. The end of the
// container then ends the process and with it the call, and stop can be called again.
func (p *fuseProcess) stop(wait time.Duration) error {
	p.cancel()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-p.done:
	case <-timer.C:
		return fmt.Errorf("%w within %s of its cancellation", errFuseOutstanding, wait)
	}
	var unstopped *ceph.NativeCommandUnstoppedError
	if !errors.As(p.err, &unstopped) {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	if err := unstopped.Stop(ctx); err != nil {
		return fmt.Errorf("stop ceph-fuse: %w", err)
	}
	return nil
}
