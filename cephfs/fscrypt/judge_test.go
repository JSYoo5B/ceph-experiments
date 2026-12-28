package fscrypt_test

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	ceph "github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

type kernelMountReport struct {
	Errno    *int   `json:"errno"`
	Monitors int    `json:"monitors"`
	KeyType  *int   `json:"key_type"`
	Error    string `json:"error"`
}

func (r kernelMountReport) validate() error {
	if r.KeyType == nil || r.Errno == nil {
		return fmt.Errorf("kernel mount probe missing key_type or errno: %s", r.Error)
	}
	return nil
}

// Client paths of the case. Each mounts CephFS in a client container that
// the test starts and owns.
const (
	kernelPath = "kernel"
	fusePath   = "fuse"
)

// Missing prerequisites identified by admission or mount.
const (
	fscryptNeedsKernelFS = "kernel ceph filesystem"
	fscryptNeedsBinary   = "ceph-fuse binary"
	fscryptNeedsDevice   = "/dev/fuse device"
	fscryptNeedsSysAdmin = "CAP_SYS_ADMIN"
	fscryptNeedsProfile  = "security profile"
	fscryptNeedsAESKey   = "AES Cephx key"
)

// fscryptRefusal is the typed refusal of one client path: what is missing
// and the native answer that shows it.
type fscryptRefusal struct {
	Path        string
	Requirement string
	Detail      string
}

func (r *fscryptRefusal) Error() string {
	return "CephFS fscrypt over the " + r.Path + " client refused: " + r.Requirement + ": " + r.Detail
}

// Errno values of the Linux x86_64 and arm64 ABIs that the classification
// reads.
const (
	errnoEPERM      = 1
	errnoENOENT     = 2
	errnoEACCES     = 13
	errnoENODEV     = 19
	errnoEINVAL     = 22
	errnoENOTTY     = 25
	errnoENOSYS     = 38
	errnoENODATA    = 61
	errnoEOPNOTSUPP = 95
	errnoENOKEY     = 126
)

// fscryptAdmission is what fscryptProbe's "admit" command reports about a
// client container: the kernel release and whether it has registered the
// ceph and fuse filesystem types (read from /proc/filesystems, so nothing
// is loaded), the ceph-fuse binary, the /dev/fuse device, CAP_SYS_ADMIN in
// the effective set and the security label.
type fscryptAdmission struct {
	Kernel      string `json:"kernel"`
	Machine     string `json:"machine"`
	KernelCeph  bool   `json:"kernel_ceph"`
	KernelFuse  bool   `json:"kernel_fuse"`
	CephFuse    bool   `json:"ceph_fuse"`
	DeviceErrno *int   `json:"device_errno"`
	CapSysAdmin bool   `json:"cap_sys_admin"`
	Label       string `json:"label"`
}

// refusal classifies the admission of path, without mounting: nil when a
// mount can be tried.
func (a fscryptAdmission) refusal(path string) *fscryptRefusal {
	refuse := func(requirement, detail string) *fscryptRefusal {
		return &fscryptRefusal{Path: path, Requirement: requirement, Detail: detail}
	}
	switch path {
	case kernelPath:
		if !a.KernelCeph {
			return refuse(fscryptNeedsKernelFS, "kernel "+a.Kernel+" has not registered the ceph filesystem type (/proc/filesystems); the test never loads a module")
		}
	case fusePath:
		switch {
		case !a.CephFuse:
			return refuse(fscryptNeedsBinary, "the image has no executable /usr/bin/ceph-fuse")
		case !a.KernelFuse:
			return refuse(fscryptNeedsKernelFS, "kernel "+a.Kernel+" has not registered the fuse filesystem type (/proc/filesystems)")
		case a.DeviceErrno != nil:
			return refuse(fscryptNeedsDevice, "open /dev/fuse: errno "+strconv.Itoa(*a.DeviceErrno))
		}
	default:
		return refuse("client path", "unknown client path "+strconv.Quote(path))
	}
	if !a.CapSysAdmin {
		return refuse(fscryptNeedsSysAdmin, "CAP_SYS_ADMIN is not in the effective set")
	}
	return nil
}

// mountRefusal classifies the errno of a refused mount(2) of path that the
// admission let through: a missing privilege or security allowance is a
// refusal, any other errno is a failed supported operation (nil).
func mountRefusal(path string, errno int, admission fscryptAdmission) *fscryptRefusal {
	switch errno {
	case errnoEPERM:
		return &fscryptRefusal{Path: path, Requirement: fscryptNeedsSysAdmin, Detail: fmt.Sprintf("mount(2): EPERM (CAP_SYS_ADMIN effective=%t)", admission.CapSysAdmin)}
	case errnoEACCES:
		return &fscryptRefusal{Path: path, Requirement: fscryptNeedsProfile, Detail: fmt.Sprintf("mount(2): EACCES under security label %q", admission.Label)}
	case errnoENODEV:
		return &fscryptRefusal{Path: path, Requirement: fscryptNeedsKernelFS, Detail: "mount(2): ENODEV, the kernel has no such filesystem type"}
	}
	return nil
}

// fuseProcess is one ceph-fuse process, run in the foreground under
// RunNativeCommand by a worker goroutine. The worker assigns result and err
// and then closes done; nothing reads them before done is closed.
type fuseProcess struct {
	cancel context.CancelFunc
	done   chan struct{}
	result ceph.NativeCommandResult
	err    error
}

// errFuseOutstanding reports a ceph-fuse call that has not returned yet.
var errFuseOutstanding = errors.New("ceph-fuse call has not returned")

// stop cancels the ceph-fuse call and waits up to wait for its worker to
// return. Only then does it read the call's error, and a command that the
// call could not confirm as stopped is stopped within its own bound of
// wait. A worker that does not return within wait is reported with
// errFuseOutstanding, and its result is left alone; terminating the
// container ends the command and so the call, and stop can be called again
// after that.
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

// probeExec is one fscryptProbe run through SessionExec: its exit
// code, its combined output and the exec error.
type probeExec struct {
	Code   int
	Output string
	Err    error
}

// decode decodes the run's JSON result into value, or names why the run
// has none.
func (e probeExec) decode(value any) error {
	if e.Err != nil {
		return fmt.Errorf("exec: %w", e.Err)
	}
	if e.Code != 0 {
		return fmt.Errorf("exit %d: %.1024s", e.Code, e.Output)
	}
	if err := json.Unmarshal([]byte(LastJSONLine(e.Output)), value); err != nil {
		return fmt.Errorf("no JSON result: %w: %.1024s", err, e.Output)
	}
	return nil
}

// emergencyUnmountError checks the lazy unmount of point that a cleanup
// after a failure runs: umount is the probe's umount2 call and listing the
// probe's mount listing below point taken after it. It returns nil once the
// listing shows no mount below point and umount2 either succeeded or
// answered EINVAL, which means that nothing was mounted there, as after a
// mount that failed before it appeared. Otherwise it names the failed step,
// including a mount that is still there.
func emergencyUnmountError(point string, umount, listing probeExec) error {
	var unmounted struct {
		Errno *int `json:"errno"`
	}
	if err := umount.decode(&unmounted); err != nil {
		return fmt.Errorf("umount2 %s: %w", point, err)
	}
	if unmounted.Errno == nil {
		return fmt.Errorf("umount2 %s: no errno in %.1024s", point, umount.Output)
	}
	var mounts struct {
		Mounts *[][]string `json:"mounts"`
	}
	if err := listing.decode(&mounts); err != nil {
		return fmt.Errorf("mount listing after umount2 %s: %w", point, err)
	}
	if mounts.Mounts == nil {
		return fmt.Errorf("mount listing after umount2 %s: no mounts in %.1024s", point, listing.Output)
	}
	if len(*mounts.Mounts) != 0 {
		return fmt.Errorf("umount2 %s: errno %d, still mounted: %v", point, *unmounted.Errno, *mounts.Mounts)
	}
	if errno := *unmounted.Errno; errno != 0 && errno != errnoEINVAL {
		return fmt.Errorf("umount2 %s: errno %d", point, errno)
	}
	return nil
}

// Key status values of FS_IOC_GET_ENCRYPTION_KEY_STATUS and the removal
// status flags of FS_IOC_REMOVE_ENCRYPTION_KEY.
const (
	keyAbsent              = 1
	keyPresent             = 2
	keyIncompletelyRemoved = 3
	removalFilesBusy       = 1
)

type fscryptRetained struct {
	Before        string `json:"before"`
	RemoveErrno   int    `json:"remove_errno"`
	RemoveFlags   *int   `json:"remove_flags"`
	BusyStatus    int    `json:"busy_status"`
	Retained      string `json:"retained"`
	RetainedErrno int    `json:"retained_errno"`
	OtherErrno    int    `json:"other_errno"`
	FinalErrno    int    `json:"final_errno"`
	FinalFlags    *int   `json:"final_flags"`
	FinalStatus   int    `json:"final_status"`
	ReopenErrno   int    `json:"reopen_errno"`
}

func (r fscryptRetained) matches(plaintext []byte) bool {
	return r.Before == hex.EncodeToString(plaintext) && r.RemoveErrno == 0 &&
		r.RemoveFlags != nil && *r.RemoveFlags&removalFilesBusy != 0 && r.BusyStatus == keyIncompletelyRemoved &&
		r.RetainedErrno == 0 && r.Retained == r.Before && r.OtherErrno == errnoENOKEY &&
		r.FinalStatus == keyAbsent && (r.ReopenErrno == errnoENOENT || r.ReopenErrno == errnoENOKEY)
}

type fscryptEntry struct {
	Name     string `json:"name"`
	Mode     uint32 `json:"mode"`
	Size     int64  `json:"size"`
	Ino      uint64 `json:"ino"`
	MtimeNS  int64  `json:"mtime_ns"`
	Data     string `json:"data"`
	Target   string `json:"target"`
	Children *int   `json:"children"`
	Errno    int    `json:"errno"`
}

func (e fscryptEntry) plainName() string {
	name, _ := hex.DecodeString(e.Name)
	return string(name)
}

// The fixture uses a 39-byte symlink target. On the qualified kernel build
// its encoded target occupies 96 bytes. FUSE exposes the plaintext length.
func (keyed fscryptEntry) checkLockedMetadata(clientPath string, locked fscryptEntry) error {
	if locked.Mode != keyed.Mode || locked.MtimeNS != keyed.MtimeNS {
		return fmt.Errorf("%s: locked mode/mtime differ on inode %d", clientPath, keyed.Ino)
	}
	want := keyed.Size
	switch keyed.Mode & 0o170000 {
	case 0o100000:
	case 0o120000:
		if clientPath == kernelPath {
			want = 96
		}
	default:
		return nil
	}
	if locked.Size != want {
		return fmt.Errorf("%s: locked inode %d size %d, want %d", clientPath, keyed.Ino, locked.Size, want)
	}
	return nil
}

// qualifiedView reports whether the client is one whose answers earlier runs
// established: Linux 6.8.0 on x86-64 with a release of experiment.json. Its
// policy query, its policy for a key never added, its locked metadata and the
// snapshot name in its locked view are required. Any other client runs the
// same probes, and these answers are logged without being required. release is
// the cluster's for the kernel client and the one that the ceph-fuse binary
// reports for ceph-fuse.
func (a fscryptAdmission) qualifiedView(release string) bool {
	return a.Machine == "x86_64" && strings.HasPrefix(a.Kernel, "6.8.0-") &&
		slices.Contains([]string{"19.2.5", "20.2.4", "21.2.0"}, release)
}

// policySupport reports from the answer to the policy query on an empty
// directory whether the client implements the fscrypt ioctls. A qualified
// client must give its established answer: a successful query on an old FUSE
// client is also a change in behavior. For other clients, ENODATA (no policy)
// is support. ENOTTY and EOPNOTSUPP come from a client without fscrypt, and
// EINVAL and ENOSYS from a ceph-fuse that does not know the ioctl. The kernel
// client must have support everywhere, and any other errno is an error.
func policySupport(path, release string, errno int, qualified bool) (bool, error) {
	if qualified {
		want := errnoENODATA
		if path == fusePath && release != "21.2.0" {
			want = errnoENOTTY
		}
		if errno != want {
			return false, fmt.Errorf("%s %s: FS_IOC_GET_ENCRYPTION_POLICY_EX on empty directory returned errno %d, want %d", path, release, errno, want)
		}
		return errno == errnoENODATA, nil
	}
	switch errno {
	case errnoENODATA:
		return true, nil
	case errnoENOTTY, errnoEOPNOTSUPP, errnoEINVAL, errnoENOSYS:
		if path == fusePath {
			return false, nil
		}
	}
	return false, fmt.Errorf("%s %s: FS_IOC_GET_ENCRYPTION_POLICY_EX on empty directory returned errno %d", path, release, errno)
}
