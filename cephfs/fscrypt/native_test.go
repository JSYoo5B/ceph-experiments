package fscrypt_test

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	ceph "github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	cephfssession "github.com/JSYoo5B/ceph-testcontainers-go/cephfs/session"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/exec"
)

// fscryptProbe mounts CephFS and calls the fscrypt ioctls. Each command prints
// one JSON object.
//
//go:embed probe.py
var fscryptProbe string

// TestCephFSFscrypt observes the fscrypt API of the Linux kernel client and of
// ceph-fuse on one filesystem.
func TestCephFSFscrypt(t *testing.T) {
	requireHost(t)
	lab := harness.Start(t)
	c := newFscryptCluster(t, lab)
	for _, path := range []string{kernelPath, fusePath} {
		t.Run(path, func(t *testing.T) {
			testFscryptPath(t, c.in(t), path)
		})
	}
}

func testFscryptPath(t *testing.T, c *fscryptCluster, path string) {
	// Given client a with a mount of the filesystem and three empty
	// directories. A client without the privileges to mount is refused.
	p := newFscryptCase(t, c, path)

	// When client a asks for the policy of an empty directory.
	supported := p.queryPolicy(t)

	// Then the answer shows whether the client has the fscrypt ioctls.
	if !supported {
		p.a.umount(t, c.lab.Ctx)
		c.lab.Observe(path+": fscrypt ioctls", "absent")
		return
	}

	// When client a encrypts a directory, next to a plain control directory
	// with the same files, and client b mounts the filesystem without the key.
	p.encryptDirectory(t)
	p.mountWithoutKey(t)

	// Then b and the stored objects show nothing of the plaintext, also after
	// a loses the key and until it adds the key again.
	p.requireLockedForB(t)
	p.requireEncryptedObjects(t)
	p.requireLockedAfterKeyRemoval(t)
	p.requireUnlockedAfterRemount(t)
	snapshotName := p.observeSnapshotName(t)
	p.release(t)
	c.lab.Observe(path+": fscrypt ioctls", "present")
	c.lab.Observe(path+": snapshot name without the key", snapshotName)
}

// fscryptCluster is the experiment's cluster: one filesystem with one active
// MDS. Its keys are AES, because the kernel client decodes only AES Cephx keys
// and tickets, and Tentacle 20.2.4 and later default to aes256k.
type fscryptCluster struct {
	lab     *harness.Lab
	mds     string
	version string
}

func newFscryptCluster(t *testing.T, lab *harness.Lab) *fscryptCluster {
	t.Helper()
	status, err := lab.FS.MDSStatus(lab.Ctx)
	if err != nil || len(status.Active) != 1 {
		t.Fatalf("want one active MDS: %+v, %v", status, err)
	}
	return &fscryptCluster{lab: lab, mds: status.Active[0].Name, version: NativeBinaryRelease(t, lab.Ctx, lab.Client, "ceph")}
}

// in returns the cluster for the subtest t.
func (c *fscryptCluster) in(t *testing.T) *fscryptCluster {
	sub := *c
	sub.lab = c.lab.In(t)
	return &sub
}

func NativeBinaryRelease(t *testing.T, ctx context.Context, ctr testcontainers.Container, binary string) string {
	t.Helper()
	words := strings.Fields(harness.ExecOutput(t, ctx, ctr, binary, "--version"))
	if len(words) < 3 || words[0] != "ceph" || words[1] != "version" {
		t.Fatalf("%s --version: %q", binary, words)
	}
	return words[2]
}

func SessionExec(ctx context.Context, ctr testcontainers.Container, args ...string) (int, string, error) {
	code, r, err := ctr.Exec(ctx, args, exec.Multiplexed())
	if err != nil {
		return code, "", err
	}
	out, err := io.ReadAll(r)
	return code, string(out), errors.Join(err, ctx.Err())
}

func LastJSONLine(out string) string {
	lines := strings.Split(out, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); strings.HasPrefix(line, "{") {
			return line
		}
	}
	return ""
}

// Apply the Docker HostConfig fields to mounting clients only. Infer the
// SDK type from the testcontainers option and leave other fields intact.
func mountOptions[T any](with func(func(*T)) testcontainers.CustomizeRequestOption, path string) testcontainers.CustomizeRequestOption {
	config := `{"CapAdd":["SYS_ADMIN"],"SecurityOpt":["apparmor=unconfined"]}`
	if path == fusePath {
		config = `{"CapAdd":["SYS_ADMIN"],"SecurityOpt":["apparmor=unconfined"],"Devices":[{"PathOnHost":"/dev/fuse","PathInContainer":"/dev/fuse","CgroupPermissions":"rwm"}]}`
	}
	return with(func(host *T) {
		if err := json.Unmarshal([]byte(config), host); err != nil {
			panic(err)
		}
	})
}

// requireHost requires what both client paths need from the host, in a
// disposable container of the image under test and before the cluster starts.
func requireHost(t *testing.T) {
	t.Helper()
	image := experiment.Image(t)
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	ctr, err := testcontainers.Run(ctx, image, ceph.WithIdleEntrypoint(), mountOptions(testcontainers.WithHostConfigModifier, fusePath))
	if ctr != nil {
		testcontainers.CleanupContainer(t, ctr)
	}
	if err != nil {
		t.Fatalf("CephFS requires rootful Linux Docker, CAP_SYS_ADMIN, unconfined AppArmor and /dev/fuse: %v", err)
	}
	code, out, err := SessionExec(ctx, ctr, "python3", "-c", fscryptProbe, "admit")
	var admission fscryptAdmission
	if err := (probeExec{Code: code, Output: out, Err: err}).decode(&admission); err != nil {
		t.Fatalf("CephFS host admission: %v", err)
	}
	for _, path := range []string{kernelPath, fusePath} {
		if refusal := admission.refusal(path); refusal != nil {
			t.Fatal(refusal)
		}
	}
	if err := testcontainers.TerminateContainer(ctr); err != nil {
		t.Fatal(err)
	}
}

func (c *fscryptCluster) rados(t *testing.T, ctx context.Context, args ...string) []byte {
	t.Helper()
	result, err := c.lab.Cluster.RunNativeCommand(ctx, c.lab.Client, ceph.NativeCommand{
		Argv: append([]string{"rados"}, args...), Timeout: 2 * time.Minute, MaxStdout: 1 << 20, MaxStderr: 64 << 10, Label: "rados " + args[len(args)-2],
	})
	if err != nil || result.ExitCode != 0 || result.StdoutTruncated {
		t.Fatalf("rados %s: exit=%d err=%v truncated=%t stderr=%.1024s", strings.Join(args, " "), result.ExitCode, err, result.StdoutTruncated, result.Stderr)
	}
	return result.Stdout
}

// fscryptClient is one client container of the case with its own CephX
// identity and, once mounted, its own mount of the filesystem's root.
type fscryptClient struct {
	path     string
	name     string
	c        *fscryptCluster
	ctr      testcontainers.Container
	identity *ceph.ClientConfig
	point    string
	fuse     *fuseProcess
	mounted  bool
	// outstanding is a ceph-fuse process whose call had not returned when
	// the container was still running; it is stopped again after the
	// container is terminated.
	outstanding *fuseProcess
}

// startFscryptClient starts an idle client container for path with a fresh
// identity that may read, write and snapshot the whole filesystem, with
// every MDS permission for ceph-fuse. A
// privileged container gets CAP_SYS_ADMIN, apparmor=unconfined and, for
// ceph-fuse, /dev/fuse; the cluster's daemons and admin container keep
// their defaults. Cleanup unmounts what is still mounted, stops ceph-fuse
// and terminates the container. Each step has its own bound, so a step that
// runs out of time does not leave the next one without any, and a ceph-fuse
// call that has not returned by then is stopped again once the container is
// terminated.
func startFscryptClient(t *testing.T, ctx context.Context, c *fscryptCluster, path, name string, privileged bool) *fscryptClient {
	t.Helper()
	// ceph-fuse sets a policy through the ceph.fscrypt.auth and
	// ceph.fscrypt.file virtual xattrs, and the second one becomes a
	// synchronous setattr request. The 21.2.0 MDS answers a setattr request
	// that changes an fscrypt field with EACCES unless the session's MDS caps
	// are "allow *". The kernel client applies the policy under its
	// exclusive auth caps and flushes it with the caps, so "allow rws" is
	// enough for it.
	mds := "allow rws"
	if path == fusePath {
		mds = "allow *"
	}
	identity, err := c.lab.Cluster.CreateClient(ctx, "fscrypt-"+path+"-"+name, ceph.ClientCaps{
		Mon: "allow r", MDS: mds, OSD: "allow rw tag cephfs data=" + c.lab.FS.FilesystemName,
	})
	if err != nil {
		t.Fatal(err)
	}
	opts := []testcontainers.ContainerCustomizer{identity.WithIdentity(), ceph.WithIdleEntrypoint()}
	if privileged {
		opts = append(opts, mountOptions(testcontainers.WithHostConfigModifier, path))
	}
	f := &fscryptClient{path: path, name: name, c: c, identity: identity, point: "/mnt/cephfs"}
	// Registered before the container's cleanup, so it runs after the
	// container was terminated.
	t.Cleanup(func() {
		if f.outstanding == nil {
			return
		}
		if err := f.outstanding.stop(time.Minute); err != nil {
			t.Errorf("ceph-fuse of %s after its container was terminated: %v", name, err)
		}
	})
	ctr, err := testcontainers.Run(ctx, c.lab.Image, opts...)
	testcontainers.CleanupContainer(t, ctr)
	if err != nil {
		t.Fatal(err)
	}
	f.ctr = ctr
	t.Cleanup(func() {
		if f.mounted {
			if err := f.emergencyUnmount(umountDetach); err != nil {
				t.Errorf("cleanup of client %s: %v", name, err)
			}
		}
		if f.fuse != nil {
			err := f.fuse.stop(time.Minute)
			if errors.Is(err, errFuseOutstanding) {
				f.outstanding = f.fuse
			}
			if err != nil {
				t.Errorf("ceph-fuse of %s: %v", name, err)
			}
		}
	})
	return f
}

// umountDetach is umount2's MNT_DETACH flag: a lazy unmount.
const umountDetach = "2"

// emergencyUnmount unmounts the container's mount point with umount2 and
// flags, within its own bound, in a cleanup after a failure, and checks in
// the container's mount table that nothing is mounted below the point any
// more.
func (f *fscryptClient) emergencyUnmount(flags string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var umount, listing probeExec
	umount.Code, umount.Output, umount.Err = SessionExec(ctx, f.ctr, "python3", "-c", fscryptProbe, "umount", f.point, flags)
	listing.Code, listing.Output, listing.Err = SessionExec(ctx, f.ctr, "python3", "-c", fscryptProbe, "mounts", f.point)
	return emergencyUnmountError(f.point, umount, listing)
}

// probe runs one fscryptProbe command in the client container, with input
// as its standard input when it is not nil, and decodes its JSON result.
func (f *fscryptClient) probe(t *testing.T, ctx context.Context, value any, input []byte, args ...string) {
	t.Helper()
	command := ceph.NativeCommand{
		Argv: append([]string{"python3", "-c", fscryptProbe}, args...), Timeout: 2 * time.Minute,
		MaxStdout: 1 << 20, MaxStderr: 64 << 10, Label: "fscrypt probe " + args[0],
	}
	if input != nil {
		in := ceph.NewNativeInput()
		command.Input, command.MaxInput = in, len(input)
		go func() {
			_ = in.Write(ctx, input)
			_ = in.Close()
		}()
	}
	result, err := f.c.lab.Cluster.RunNativeCommand(ctx, f.ctr, command)
	if err != nil || result.ExitCode != 0 || json.Unmarshal([]byte(LastJSONLine(string(result.Stdout))), value) != nil {
		t.Fatalf("fscrypt probe %s in %s client %s: exit=%d err=%v stdout=%.2048s stderr=%.2048s", args[0], f.path, f.name, result.ExitCode, err, result.Stdout, result.Stderr)
	}
}

func (f *fscryptClient) admit(t *testing.T, ctx context.Context) (fscryptAdmission, *fscryptRefusal) {
	t.Helper()
	var admission fscryptAdmission
	f.probe(t, ctx, &admission, nil, "admit")
	return admission, admission.refusal(f.path)
}

// mountPoints returns the mounts of the container below its mount point,
// as mount point and filesystem type.
func (f *fscryptClient) mountPoints(t *testing.T, ctx context.Context) [][]string {
	t.Helper()
	var listing struct {
		Mounts [][]string `json:"mounts"`
	}
	f.probe(t, ctx, &listing, nil, "mounts", f.point)
	return listing.Mounts
}

// mount mounts the filesystem's root on the container's mount point, after
// an admission that refused nothing, and waits, bounded, until the mount is
// in the container's mount table. A refused mount(2) whose errno names a
// missing privilege is returned as a refusal; any other failure fails the
// test.
func (f *fscryptClient) mount(t *testing.T, ctx context.Context, admission fscryptAdmission) *fscryptRefusal {
	t.Helper()
	fstype := "ceph"
	switch f.path {
	case kernelPath:
		var mounted kernelMountReport
		f.probe(t, ctx, &mounted, nil, "kmount", f.identity.User(), f.c.lab.FS.FilesystemName, "/", f.point, "")
		if err := mounted.validate(); err != nil {
			t.Fatal(err)
		}
		if *mounted.KeyType != 1 {
			return &fscryptRefusal{Path: f.path, Requirement: fscryptNeedsAESKey, Detail: fmt.Sprintf("client %s has a Cephx key of type %d; the kernel client decodes only AES (1) keys", f.name, *mounted.KeyType)}
		}
		if *mounted.Errno != 0 {
			if refusal := mountRefusal(f.path, *mounted.Errno, admission); refusal != nil {
				return refusal
			}
			t.Fatalf("kernel mount of %s by client %s: errno %d %s (%d MONs)", f.c.lab.FS.FilesystemName, f.name, *mounted.Errno, mounted.Error, mounted.Monitors)
		}
	case fusePath:
		fstype = "fuse.ceph-fuse"
		harness.ExecOutput(t, ctx, f.ctr, "mkdir", "-p", f.point)
		mountCtx, cancel := context.WithCancel(ctx)
		process := &fuseProcess{cancel: cancel, done: make(chan struct{})}
		f.fuse = process
		argv := []string{"ceph-fuse", "-f", "--id", f.identity.User(), "--client_fs", f.c.lab.FS.FilesystemName, "--client_mount_timeout", "30", "-r", "/", f.point}
		go func() {
			defer close(process.done)
			process.result, process.err = f.c.lab.Cluster.RunNativeCommand(mountCtx, f.ctr, ceph.NativeCommand{
				Argv: argv, Timeout: 20 * time.Minute, MaxStdout: 64 << 10, MaxStderr: 256 << 10, Label: "ceph-fuse",
			})
		}()
	}
	f.mounted = true
	seen, err := harness.Poll(ctx, 2*time.Minute, 30*time.Second, 500*time.Millisecond, func(probeCtx context.Context) ([][]string, bool, error) {
		if f.fuse != nil {
			select {
			case <-f.fuse.done:
				return nil, false, fmt.Errorf("ceph-fuse ended: exit=%d err=%v stderr=%.2048s", f.fuse.result.ExitCode, f.fuse.err, f.fuse.result.Stderr)
			default:
			}
		}
		mounts := f.mountPoints(t, probeCtx)
		return mounts, slices.ContainsFunc(mounts, func(m []string) bool { return m[0] == f.point && m[1] == fstype }), nil
	})
	if err != nil {
		t.Fatalf("%s mount of client %s not in the mount table: %v: %v", f.path, f.name, seen.Value, err)
	}
	return nil
}

// umount unmounts the container's mount point and waits, bounded, until the
// container's mount table, the ceph-fuse process and the MDS have let go of
// the mount.
func (f *fscryptClient) umount(t *testing.T, ctx context.Context) {
	t.Helper()
	var unmounted struct {
		Errno int `json:"errno"`
	}
	f.probe(t, ctx, &unmounted, nil, "umount", f.point, "0")
	if unmounted.Errno != 0 {
		t.Fatalf("umount of client %s: errno %d", f.name, unmounted.Errno)
	}
	if f.fuse != nil {
		select {
		case <-f.fuse.done:
		case <-time.After(time.Minute):
			t.Fatalf("ceph-fuse of client %s did not return after umount", f.name)
		}
		if f.fuse.err != nil || f.fuse.result.ExitCode != 0 {
			t.Fatalf("ceph-fuse of client %s after umount: exit=%d err=%v", f.name, f.fuse.result.ExitCode, f.fuse.err)
		}
		f.fuse = nil
	}
	f.mounted = false
	if mounts := f.mountPoints(t, ctx); len(mounts) != 0 {
		t.Fatalf("client %s still has mounts %v", f.name, mounts)
	}
	f.sessionsGone(t, ctx)
}

// sessionsGone waits, bounded, until the MDS has no session of f's identity.
func (f *fscryptClient) sessionsGone(t *testing.T, ctx context.Context) {
	t.Helper()
	seen, err := harness.Poll(ctx, 2*time.Minute, 30*time.Second, time.Second, func(probeCtx context.Context) ([]cephfssession.Session, bool, error) {
		sessions, err := cephfssession.List(probeCtx, f.c.lab.FS)
		var own []cephfssession.Session
		for _, session := range sessions {
			if session.EntityID == f.identity.User() {
				own = append(own, session)
			}
		}
		return own, err == nil && len(own) == 0, err
	})
	if err != nil {
		t.Fatalf("MDS sessions of client %s left: %+v: %v", f.name, seen.Value, err)
	}
}

type fscryptErrno struct {
	Errno int `json:"errno"`
}

type fscryptPolicy struct {
	Errno      int    `json:"errno"`
	Version    int    `json:"version"`
	Contents   int    `json:"contents"`
	Filenames  int    `json:"filenames"`
	Flags      int    `json:"flags"`
	Identifier string `json:"identifier"`
}

type fscryptKey struct {
	Errno      int    `json:"errno"`
	Identifier string `json:"identifier"`
}

type fscryptKeyStatus struct {
	Errno  int `json:"errno"`
	Status int `json:"status"`
	Flags  int `json:"flags"`
	Users  int `json:"users"`
}

type fscryptListing struct {
	Errno   int            `json:"errno"`
	Entries []fscryptEntry `json:"entries"`
	Lookups map[string]int `json:"lookups"`
}

func (l fscryptListing) byName(name string) (fscryptEntry, bool) {
	for _, entry := range l.Entries {
		if entry.plainName() == name {
			return entry, true
		}
	}
	return fscryptEntry{}, false
}

func (l fscryptListing) byIno(ino uint64) (fscryptEntry, bool) {
	for _, entry := range l.Entries {
		if entry.Ino == ino {
			return entry, true
		}
	}
	return fscryptEntry{}, false
}

func (f *fscryptClient) inspect(t *testing.T, ctx context.Context, dir string, plain ...string) fscryptListing {
	t.Helper()
	var listing fscryptListing
	f.probe(t, ctx, &listing, nil, append([]string{"inspect", f.point + dir}, plain...)...)
	if listing.Errno != 0 {
		t.Fatalf("listing %s through client %s: errno %d", dir, f.name, listing.Errno)
	}
	return listing
}

func (f *fscryptClient) addKey(t *testing.T, ctx context.Context, key []byte) fscryptKey {
	t.Helper()
	var added fscryptKey
	f.probe(t, ctx, &added, key, "addkey", f.path, f.point)
	if added.Errno == 0 && len(added.Identifier) == 32 {
		if status := f.keyStatus(t, ctx, added.Identifier); status.Status != keyPresent {
			t.Fatalf("key not present after addition: %+v", status)
		}
	}
	return added
}

func (f *fscryptClient) getPolicy(t *testing.T, ctx context.Context, dir string) fscryptPolicy {
	t.Helper()
	var policy fscryptPolicy
	f.probe(t, ctx, &policy, nil, "getpolicy", f.path, f.point+dir)
	return policy
}

// setPolicy sets the policy of dir for the key with identifier and returns the
// errno.
func (f *fscryptClient) setPolicy(t *testing.T, ctx context.Context, dir, identifier string) int {
	t.Helper()
	var set fscryptErrno
	f.probe(t, ctx, &set, nil, "setpolicy", f.path, f.point+dir, identifier)
	return set.Errno
}

func (f *fscryptClient) keyStatus(t *testing.T, ctx context.Context, identifier string) fscryptKeyStatus {
	t.Helper()
	var status fscryptKeyStatus
	f.probe(t, ctx, &status, nil, "keystatus", f.path, f.point, identifier)
	if status.Errno != 0 {
		t.Fatalf("key status through client %s: errno %d", f.name, status.Errno)
	}
	return status
}

// fscryptNames are the plaintext names and bytes the authorized client
// seeds in the control and the encrypted directory.
type fscryptNames struct {
	file, second, link, target, sub string
	data                            []byte
}

func newFscryptNames(t *testing.T) fscryptNames {
	t.Helper()
	tag := randomHex(t, 6)
	data := make([]byte, 4096+17)
	if _, err := rand.Read(data); err != nil {
		t.Fatal(err)
	}
	return fscryptNames{
		file: "plaintext-file-" + tag + ".txt", second: "plaintext-second-" + tag + ".txt", link: "plaintext-link-" + tag,
		target: "plaintext-target-" + tag + "/elsewhere", sub: "plaintext-dir-" + tag, data: data,
	}
}

func (n fscryptNames) all() []string { return []string{n.file, n.second, n.link, n.sub} }

func randomHex(t *testing.T, n int) string {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

type fscryptSeed struct {
	Ino    uint64 `json:"ino"`
	DirIno uint64 `json:"dir_ino"`
	Size   int64  `json:"size"`
}

func (f *fscryptClient) seed(t *testing.T, ctx context.Context, dir string, n fscryptNames) fscryptSeed {
	t.Helper()
	var seeded fscryptSeed
	f.probe(t, ctx, &seeded, nil, "seed", f.point+dir, n.file, hex.EncodeToString(n.data), n.second, n.link, n.target, n.sub)
	if seeded.Size != int64(len(n.data)) {
		t.Fatalf("seeded %s through client %s: %+v", dir, f.name, seeded)
	}
	return seeded
}

// requirePlain fails unless listing is the keyed view of the seed: the
// plaintext names, the exact bytes and the link target.
func requirePlain(t *testing.T, listing fscryptListing, n fscryptNames, view string) {
	t.Helper()
	file, okFile := listing.byName(n.file)
	second, okSecond := listing.byName(n.second)
	link, okLink := listing.byName(n.link)
	_, okSub := listing.byName(n.sub)
	reversed := slices.Clone(n.data)
	slices.Reverse(reversed)
	if len(listing.Entries) != 4 || !okFile || !okSecond || !okLink || !okSub ||
		file.Data != hex.EncodeToString(n.data) || second.Data != hex.EncodeToString(reversed) || link.Target != hex.EncodeToString([]byte(n.target)) {
		t.Fatalf("%s: want the plaintext names, bytes and link target; got %d entries %s", view, len(listing.Entries), describe(listing))
	}
}

// requireLocked fails unless listing is the view of the seed without its
// key: four entries, none with a plaintext name or the plaintext link
// target, every regular file refused with ENOKEY, and every plaintext name
// unknown to a direct lookup. It returns the entries by inode.
func requireLocked(t *testing.T, listing fscryptListing, n fscryptNames, view string) {
	t.Helper()
	if len(listing.Entries) != 4 {
		t.Fatalf("%s: want four entries, got %s", view, describe(listing))
	}
	for _, entry := range listing.Entries {
		if slices.Contains(n.all(), entry.plainName()) || strings.Contains(entry.plainName(), "plaintext") {
			t.Fatalf("%s: plaintext name listed: %s", view, describe(listing))
		}
		switch entry.Mode & 0o170000 {
		case 0o100000:
			if entry.Errno != errnoENOKEY || entry.Data != "" {
				t.Fatalf("%s: regular file %q opened with errno %d, want ENOKEY: %s", view, entry.plainName(), entry.Errno, describe(listing))
			}
		case 0o120000:
			if target, _ := hex.DecodeString(entry.Target); strings.Contains(string(target), "plaintext") {
				t.Fatalf("%s: plaintext link target: %s", view, describe(listing))
			}
		}
	}
	for _, name := range n.all() {
		errno := listing.Lookups[name]
		if errno != errnoENOENT {
			t.Fatalf("%s: lookup of plaintext %q: errno %d, want ENOENT", view, name, errno)
		}
	}
}

// describe renders a listing without file contents.
func describe(listing fscryptListing) string {
	var parts []string
	for _, entry := range listing.Entries {
		part := fmt.Sprintf("%q mode=%o size=%d ino=%d errno=%d data=%dB", entry.plainName(), entry.Mode, entry.Size, entry.Ino, entry.Errno, len(entry.Data)/2)
		if entry.Target != "" {
			target, _ := hex.DecodeString(entry.Target)
			part += fmt.Sprintf(" target=%q", target)
		}
		if entry.Children != nil {
			part += fmt.Sprintf(" children=%d", *entry.Children)
		}
		parts = append(parts, part)
	}
	return fmt.Sprintf("[%s] lookups=%v", strings.Join(parts, "; "), listing.Lookups)
}

// exposed compares the keyed and the locked views by inode and reports the
// metadata that the locked view shows as it is. A qualified client must show
// the established metadata.
func exposed(t *testing.T, keyed, locked fscryptListing, clientPath string, qualified bool) string {
	t.Helper()
	var same []string
	for _, entry := range keyed.Entries {
		other, ok := locked.byIno(entry.Ino)
		if !ok {
			t.Fatalf("%s: inode %d of %q not listed", clientPath, entry.Ino, entry.plainName())
		}
		if qualified {
			if err := entry.checkLockedMetadata(clientPath, other); err != nil {
				t.Fatal(err)
			}
		}
		var fields []string
		if other.Mode == entry.Mode {
			fields = append(fields, "mode")
		}
		if other.MtimeNS == entry.MtimeNS {
			fields = append(fields, "mtime")
		}
		if other.Size == entry.Size {
			fields = append(fields, "size")
		} else {
			fields = append(fields, fmt.Sprintf("size %d for %d", other.Size, entry.Size))
		}
		same = append(same, fmt.Sprintf("%s(%s)", map[uint32]string{0o100000: "file", 0o120000: "link", 0o040000: "dir"}[entry.Mode&0o170000], strings.Join(fields, ",")))
	}
	slices.Sort(same)
	return strings.Join(same, " ")
}

// fscryptCase is one client path on the cluster with what its steps created.
type fscryptCase struct {
	c    *fscryptCluster
	ctx  context.Context
	path string
	// base is the directory of the path. It holds the encrypted directory
	// enc, the plain directory control and nokey, whose policy names a key
	// that was never added.
	base string
	// a is the client with the key, b an independent one without it.
	a, b      *fscryptClient
	admission fscryptAdmission
	// clientRelease is the client's release. The answers of a qualified client are
	// required, those of another one are only logged.
	clientRelease string
	qualified     bool

	key, wrongKey      fscryptMasterKey
	policy             fscryptPolicy
	names              fscryptNames
	encrypted, control fscryptSeed
	keyed              fscryptListing
}

// fscryptMasterKey is a raw key and the identifier it got when it was added.
type fscryptMasterKey struct {
	raw        []byte
	identifier string
}

func newMasterKey(t *testing.T) fscryptMasterKey {
	t.Helper()
	raw := make([]byte, 64)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	return fscryptMasterKey{raw: raw}
}

// newFscryptCase requires that an unprivileged container is refused, mounts
// client a and creates the empty directories.
func newFscryptCase(t *testing.T, c *fscryptCluster, path string) *fscryptCase {
	t.Helper()
	p := &fscryptCase{c: c, ctx: c.lab.Ctx, path: path, base: "/fscrypt-" + path}
	plain := startFscryptClient(t, p.ctx, c, path, "unprivileged", false)
	if _, refused := plain.admit(t, p.ctx); refused == nil {
		t.Fatalf("an unprivileged %s client container was admitted", path)
	} else {
		t.Logf("unprivileged control: %v", refused)
	}
	if err := testcontainers.TerminateContainer(plain.ctr); err != nil {
		t.Fatal(err)
	}
	p.a, p.admission = p.mountClient(t, "a")
	at := p.a.point + p.base
	c.lab.ExecIn(p.a.ctr, "mkdir", "-p", at+"/control", at+"/enc", at+"/nokey")
	return p
}

// mountClient starts a privileged client and mounts the filesystem in it.
func (p *fscryptCase) mountClient(t *testing.T, name string) (*fscryptClient, fscryptAdmission) {
	t.Helper()
	client := startFscryptClient(t, p.ctx, p.c, p.path, name, true)
	admission, refused := client.admit(t, p.ctx)
	if refused != nil {
		t.Fatal(refused)
	}
	if refused := client.mount(t, p.ctx, admission); refused != nil {
		t.Fatal(refused)
	}
	return client, admission
}

// queryPolicy reads the policy of the empty, unencrypted directory through
// client a and returns whether the client implements fscrypt.
func (p *fscryptCase) queryPolicy(t *testing.T) bool {
	t.Helper()
	query := p.a.getPolicy(t, p.ctx, p.base+"/enc")
	// The client whose behavior is observed: the host kernel's CephFS
	// client for the cluster's release, or the ceph-fuse binary that this
	// container runs, whatever image supplied it.
	p.clientRelease = p.c.version
	if p.path == fusePath {
		p.clientRelease = NativeBinaryRelease(t, p.ctx, p.a.ctr, "ceph-fuse")
	}
	if p.clientRelease != p.c.version {
		t.Fatalf("ceph-fuse %s differs from cluster %s", p.clientRelease, p.c.version)
	}
	p.qualified = p.admission.qualifiedView(p.clientRelease)
	t.Logf("%s client %s on Linux %s %s: errno %d on directory policy query, established answers required: %t", p.path, p.clientRelease, p.admission.Kernel, p.admission.Machine, query.Errno, p.qualified)
	supported, err := policySupport(p.path, p.clientRelease, query.Errno, p.qualified)
	if err != nil {
		t.Fatal(err)
	}
	return supported
}

// encryptDirectory sets the policies through client a, the one of the data
// directory with a real key, and writes the same files into the encrypted and
// the control directory. Client a must read them back in plaintext.
func (p *fscryptCase) encryptDirectory(t *testing.T) {
	t.Helper()
	// A qualified client accepts a policy whose key was never added, because
	// this container is privileged.
	if errno := p.a.setPolicy(t, p.ctx, p.base+"/nokey", randomHex(t, 16)); p.qualified && errno != 0 {
		t.Fatalf("privileged policy for a never-added key: errno %d", errno)
	} else {
		t.Logf("policy for a never-added key: errno %d", errno)
	}

	p.key = newMasterKey(t)
	added := p.a.addKey(t, p.ctx, p.key.raw)
	if added.Errno != 0 || len(added.Identifier) != 32 {
		t.Fatalf("add the key through client a: %+v", added)
	}
	p.key.identifier = added.Identifier
	if errno := p.a.setPolicy(t, p.ctx, p.base+"/enc", added.Identifier); errno != 0 {
		t.Fatalf("set the v2 policy through client a: errno %d", errno)
	}
	p.policy = p.a.getPolicy(t, p.ctx, p.base+"/enc")
	if policy := p.policy; policy.Errno != 0 || policy.Version != 2 || policy.Contents != 1 || policy.Filenames != 4 || policy.Flags != 3 || policy.Identifier != added.Identifier {
		t.Fatalf("policy read back through client a: %+v, want v2 AES-256-XTS/AES-256-CTS pad 32 with %s", policy, added.Identifier)
	}

	p.names = newFscryptNames(t)
	p.encrypted = p.a.seed(t, p.ctx, p.base+"/enc", p.names)
	p.control = p.a.seed(t, p.ctx, p.base+"/control", p.names)
	p.keyed = p.a.inspect(t, p.ctx, p.base+"/enc")
	requirePlain(t, p.keyed, p.names, "client a with the key")
}

// mountWithoutKey mounts client b, which must see the policy but not the key
// of client a.
func (p *fscryptCase) mountWithoutKey(t *testing.T) {
	t.Helper()
	p.b, _ = p.mountClient(t, "b")
	if status := p.b.keyStatus(t, p.ctx, p.key.identifier); status.Status != keyAbsent {
		t.Fatalf("client b sees client a's key: %+v", status)
	}
	if policy := p.b.getPolicy(t, p.ctx, p.base+"/enc"); policy != p.policy {
		t.Fatalf("policy read through client b: %+v", policy)
	}
}

// requireLockedForB requires that client b sees the encrypted directory
// locked, without a key and with a wrong one, and the control directory in
// plaintext.
func (p *fscryptCase) requireLockedForB(t *testing.T) {
	t.Helper()
	locked := p.requireLocked(t, p.b, "client b without the key")
	t.Logf("locked metadata: %s", exposed(t, p.keyed, locked, p.path, p.qualified))
	requirePlain(t, p.b.inspect(t, p.ctx, p.base+"/control"), p.names, "client b, control directory")

	p.wrongKey = newMasterKey(t)
	added := p.b.addKey(t, p.ctx, p.wrongKey.raw)
	if added.Errno != 0 || len(added.Identifier) != 32 || added.Identifier == p.key.identifier {
		t.Fatalf("add a wrong key through client b: %+v", added)
	}
	p.wrongKey.identifier = added.Identifier
	p.requireLocked(t, p.b, "client b with a wrong key")
}

// requireLocked requires the locked view of the encrypted directory through
// client and returns it.
func (p *fscryptCase) requireLocked(t *testing.T, client *fscryptClient, view string) fscryptListing {
	t.Helper()
	listing := client.inspect(t, p.ctx, p.base+"/enc", p.names.all()...)
	requireLocked(t, listing, p.names, view)
	return listing
}

// requireEncryptedObjects requires that RADOS stores the bytes and names of
// the encrypted directory without plaintext and those of the control directory
// as they are. The journal flush puts the dentries in the directory objects.
func (p *fscryptCase) requireEncryptedObjects(t *testing.T) {
	t.Helper()
	c, names := p.c, p.names
	if _, err := c.lab.Cluster.Ceph(p.ctx, "tell", "mds."+c.mds, "flush", "journal"); err != nil {
		t.Fatal(err)
	}
	object := func(ino uint64) string { return fmt.Sprintf("%x.%08x", ino, 0) }
	stored := c.rados(t, p.ctx, "-p", c.lab.FS.DataPool, "get", object(p.encrypted.Ino), "-")
	control := c.rados(t, p.ctx, "-p", c.lab.FS.DataPool, "get", object(p.control.Ino), "-")
	if !bytes.Equal(control, names.data) {
		t.Fatalf("control file object %s: %d bytes, equal %t", object(p.control.Ino), len(control), bytes.Equal(control, names.data))
	}
	if len(stored) != 8192 || bytes.Contains(stored, names.data[:32]) || bytes.Contains(stored, names.data[len(names.data)-32:]) {
		t.Fatalf("encrypted file object %s: %d bytes, expected 8192 without plaintext samples", object(p.encrypted.Ino), len(stored))
	}
	encKeys := string(c.rados(t, p.ctx, "-p", c.lab.FS.MetadataPool, "listomapkeys", object(p.encrypted.DirIno)))
	controlKeys := string(c.rados(t, p.ctx, "-p", c.lab.FS.MetadataPool, "listomapkeys", object(p.control.DirIno)))
	if !strings.Contains(controlKeys, names.file+"_head") || strings.Contains(encKeys, "plaintext") || len(strings.Fields(encKeys)) != 4 {
		t.Fatalf("directory objects: control keys %q, encrypted keys %q", controlKeys, encKeys)
	}
}

// requireLockedAfterKeyRemoval removes the key while client a keeps a file
// open. Once it is gone, the plaintext path no longer opens: ENOENT where the
// name no longer resolves, ENOKEY where it does but the contents stay locked.
func (p *fscryptCase) requireLockedAfterKeyRemoval(t *testing.T) {
	t.Helper()
	var retained fscryptRetained
	dir := p.a.point + p.base + "/enc/"
	p.a.probe(t, p.ctx, &retained, nil, "retain", p.path, p.a.point, p.key.identifier, dir+p.names.file, dir+p.names.second)
	description := fmt.Sprintf("remove errno=%d flags=%v status=%d; retained fd read equal=%t errno=%d; other file open errno=%d; after close remove errno=%d flags=%v status=%d; reopen errno=%d",
		retained.RemoveErrno, deref(retained.RemoveFlags), retained.BusyStatus, retained.Retained == hex.EncodeToString(p.names.data), retained.RetainedErrno,
		retained.OtherErrno, retained.FinalErrno, deref(retained.FinalFlags), retained.FinalStatus, retained.ReopenErrno)
	if !retained.matches(p.names.data) {
		t.Fatalf("key removal with a retained open file: %s", description)
	}
	t.Logf("key removal with a retained open file: %s", description)
	p.requireLocked(t, p.a, "client a after the key removal")
}

// requireUnlockedAfterRemount remounts client a, which starts locked. The same
// key unlocks it again.
func (p *fscryptCase) requireUnlockedAfterRemount(t *testing.T) {
	t.Helper()
	p.a.umount(t, p.ctx)
	if refused := p.a.mount(t, p.ctx, p.admission); refused != nil {
		t.Fatal(refused)
	}
	p.requireLocked(t, p.a, "client a after the remount")
	readded := p.a.addKey(t, p.ctx, p.key.raw)
	if readded.Errno != 0 || readded.Identifier != p.key.identifier {
		t.Fatalf("add the key again after the remount: %+v, want %s", readded, p.key.identifier)
	}
	requirePlain(t, p.a.inspect(t, p.ctx, p.base+"/enc"), p.names, "client a after the remount with the key")
}

// observeSnapshotName takes a snapshot of the encrypted directory through
// client a and returns whether client b, without the key, lists its name in
// "plaintext" or "encrypted". The snapshot must be readable for a and locked
// for b.
func (p *fscryptCase) observeSnapshotName(t *testing.T) string {
	t.Helper()
	const snapName = "fscrypt-snapshot"
	snapshots := p.base + "/enc/.snap"
	var snapped fscryptErrno
	p.a.probe(t, p.ctx, &snapped, nil, "mkdir", p.a.point+snapshots+"/"+snapName)
	if snapped.Errno != 0 {
		t.Fatalf("snapshot of the encrypted directory through client a: errno %d", snapped.Errno)
	}
	keyed := p.a.inspect(t, p.ctx, snapshots)
	if _, ok := keyed.byName(snapName); !ok || len(keyed.Entries) != 1 {
		t.Fatalf("client a with the key lists the snapshots %s", describe(keyed))
	}
	requirePlain(t, p.a.inspect(t, p.ctx, snapshots+"/"+snapName), p.names, "client a, snapshot with the key")
	locked := p.b.inspect(t, p.ctx, snapshots, snapName)
	if len(locked.Entries) != 1 {
		t.Fatalf("client b without the key lists the snapshots %s", describe(locked))
	}
	visible := locked.Entries[0].plainName() == snapName
	if p.qualified && visible != (p.path == fusePath) {
		t.Fatalf("%s: unexpected plaintext snapshot name visibility %t", p.path, visible)
	}
	requireLocked(t, p.b.inspect(t, p.ctx, snapshots+"/"+locked.Entries[0].plainName(), p.names.all()...), p.names, "client b, snapshot without the key")
	var unsnapped fscryptErrno
	p.a.probe(t, p.ctx, &unsnapped, nil, "rmdir", p.a.point+snapshots+"/"+snapName)
	if unsnapped.Errno != 0 {
		t.Fatalf("remove the snapshot through client a: errno %d", unsnapped.Errno)
	}
	if visible {
		return "plaintext"
	}
	return "encrypted"
}

// release removes the keys and mounts that the steps added. A key whose inodes
// the client still caches stays incompletely removed until the unmount.
func (p *fscryptCase) release(t *testing.T) {
	t.Helper()
	for _, removal := range []struct {
		client *fscryptClient
		key    fscryptMasterKey
	}{{p.a, p.key}, {p.b, p.wrongKey}} {
		var removed fscryptErrno
		removal.client.probe(t, p.ctx, &removed, nil, "removekey", p.path, removal.client.point, removal.key.identifier)
		status := removal.client.keyStatus(t, p.ctx, removal.key.identifier)
		if removed.Errno != 0 || (status.Status != keyAbsent && status.Status != keyIncompletelyRemoved) {
			t.Fatalf("remove key %s through client %s: errno %d, then %+v", removal.key.identifier, removal.client.name, removed.Errno, status)
		}
		t.Logf("client %s: key status %d after the removal", removal.client.name, status.Status)
		removal.client.umount(t, p.ctx)
	}
	for _, client := range []*fscryptClient{p.a, p.b} {
		if err := testcontainers.TerminateContainer(client.ctr); err != nil {
			t.Fatal(err)
		}
	}
}

func deref(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}
