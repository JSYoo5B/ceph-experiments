package fscrypt

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

func TestHostRefusal(t *testing.T) {
	missing := errnoENOENT
	for name, c := range map[string]struct {
		path   string
		change func(*host)
		want   string
	}{
		"kernel with everything":         {kernelPath, func(*host) {}, ""},
		"kernel without ceph registered": {kernelPath, func(h *host) { h.KernelCeph = false }, "ceph filesystem type"},
		"kernel without CAP_SYS_ADMIN":   {kernelPath, func(h *host) { h.CapSysAdmin = false }, "CAP_SYS_ADMIN"},
		"kernel does not need FUSE":      {kernelPath, func(h *host) { h.CephFuse, h.KernelFuse, h.DeviceErrno = false, false, &missing }, ""},
		"fuse with everything":           {fusePath, func(*host) {}, ""},
		"fuse without the binary":        {fusePath, func(h *host) { h.CephFuse = false }, "/usr/bin/ceph-fuse"},
		"fuse without fuse registered":   {fusePath, func(h *host) { h.KernelFuse = false }, "fuse filesystem type"},
		"fuse without the device":        {fusePath, func(h *host) { h.DeviceErrno = &missing }, "/dev/fuse"},
		"fuse without CAP_SYS_ADMIN":     {fusePath, func(h *host) { h.CapSysAdmin = false }, "CAP_SYS_ADMIN"},
		"fuse does not need kernel ceph": {fusePath, func(h *host) { h.KernelCeph = false }, ""},
	} {
		h := host{Kernel: "6.8.0", KernelCeph: true, KernelFuse: true, CephFuse: true, CapSysAdmin: true}
		c.change(&h)
		err := h.refusal(c.path)
		if (err == nil) != (c.want == "") || (err != nil && !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

func TestIsReference(t *testing.T) {
	reference := host{Machine: "x86_64", Kernel: "6.8.0-117-generic"}
	for _, release := range []string{"19.2.5", "20.2.4", "21.2.0"} {
		if !reference.isReference(release) {
			t.Errorf("%s lost its required answers", release)
		}
		for _, other := range []host{
			{Machine: "aarch64", Kernel: reference.Kernel},
			{Machine: reference.Machine, Kernel: "6.11.0-8-generic"},
			{Machine: reference.Machine, Kernel: "6.80.0-1-generic"},
		} {
			if other.isReference(release) {
				t.Errorf("%s on %+v has required answers", release, other)
			}
		}
	}
	for _, release := range []string{"20.2.6", "21.2.1", ""} {
		if reference.isReference(release) {
			t.Errorf("release %q has required answers", release)
		}
	}
}

func TestDetachError(t *testing.T) {
	for name, c := range map[string]struct{ output, want string }{
		"detached":                               {`{"errno": 0, "mounts": []}`, ""},
		"detached after other output":            {"ceph-fuse: shutting down\n{\"errno\": 0, \"mounts\": []}\n", ""},
		"nothing was mounted":                    {`{"errno": 22, "mounts": []}`, ""},
		"refused":                                {`{"errno": 1, "mounts": [["/mnt/cephfs", "ceph"]]}`, "errno 1, still mounted: [[/mnt/cephfs ceph]]"},
		"succeeded but the mount is still there": {`{"errno": 0, "mounts": [["/mnt/cephfs", "ceph"]]}`, "still mounted"},
		"refused without a mount":                {`{"errno": 16, "mounts": []}`, "errno 16"},
		"no answer":                              {"nothing", "no complete answer"},
		"no output":                              {"", "no complete answer"},
		"no errno":                               {`{"mounts": []}`, "no complete answer"},
		"no mounts":                              {`{"errno": 0}`, "no complete answer"},
	} {
		err := detachError(c.output)
		if (err == nil) != (c.want == "") || (err != nil && !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

// The goroutine assigns the result as soon as the call is canceled but closes done only when
// released. So the first stop runs out of time, and under the race detector a read of the
// result there fails the test. The second stop reads the result and tries to stop the process,
// which a zero NativeCommandUnstoppedError refuses.
func TestFuseProcessStop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	process := &fuseProcess{cancel: cancel, done: make(chan struct{})}
	release := make(chan struct{})
	go func() {
		defer close(process.done)
		<-ctx.Done()
		process.result, process.err = ceph.NativeCommandResult{ExitCode: 1}, &ceph.NativeCommandUnstoppedError{}
		<-release
	}()
	if err := process.stop(10 * time.Millisecond); !errors.Is(err, errFuseOutstanding) {
		t.Fatalf("before the goroutine returned: %v, want errFuseOutstanding", err)
	}
	close(release)
	err := process.stop(time.Minute)
	if err == nil || errors.Is(err, errFuseOutstanding) || !strings.Contains(err.Error(), "has no invocation") {
		t.Fatalf("after the goroutine returned: %v, want the refused stop of the process", err)
	}
}

// The request numbers are those of the Linux UAPI for the kernel client and the ones with a
// fixed size that ceph-fuse 21.2.0 declares.
func TestRequestNumbers(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not installed")
	}
	out, err := exec.Command(python, "-c", fscryptIoctlProgram, "requests").Output()
	if err != nil {
		t.Fatal(err)
	}
	var requests map[string]map[string]uint32
	if err := json.Unmarshal(out, &requests); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for path, numbers := range map[string]map[string]uint32{
		kernelPath: {"set": 0x800c6613, "get": 0xc0096616, "add": 0xc0506617, "remove": 0xc0406618, "status": 0xc080661a},
		fusePath:   {"set": 0xc0186613, "get": 0xc0206616, "add": 0xc0906617, "remove": 0xc0406618, "status": 0xc080661a},
	} {
		for name, want := range numbers {
			if got := requests[path][name]; got != want {
				t.Errorf("%s %s: %#x, want %#x", path, name, got, want)
			}
		}
	}
}

func TestPolicySupport(t *testing.T) {
	errnos := []int{0, errnoENOTTY, errnoENODATA, errnoEOPNOTSUPP, errnoEINVAL, errnoENOSYS, errnoENOKEY, errnoEACCES}
	for _, path := range []string{kernelPath, fusePath} {
		for _, errno := range errnos {
			for _, release := range []string{"19.2.5", "20.2.4", "21.2.0"} {
				supported := path == kernelPath || release == "21.2.0"
				ok := (supported && errno == errnoENODATA) || (!supported && errno == errnoENOTTY)
				got, err := policySupport(path, release, errno, true)
				if (err == nil) != ok || got != (ok && supported) {
					t.Errorf("reference %s %s, errno %d: %t, %v, want accepted: %t", path, release, errno, got, err, ok)
				}
			}
			support := errno == errnoENODATA
			refusal := path == fusePath && (errno == errnoENOTTY || errno == errnoEOPNOTSUPP || errno == errnoEINVAL || errno == errnoENOSYS)
			got, err := policySupport(path, "20.2.6", errno, false)
			if (err == nil) != (support || refusal) || got != support {
				t.Errorf("other %s client, errno %d: %t, %v", path, errno, got, err)
			}
		}
	}
}

func TestRemovalIsExpected(t *testing.T) {
	content := []byte("content of the open file")
	busy, none := removalFilesBusy, 0
	good := removal{Before: hex.EncodeToString(content), RemoveFlags: &busy, BusyStatus: keyIncompletelyRemoved,
		Held: hex.EncodeToString(content), OtherErrno: errnoENOKEY, FinalStatus: keyAbsent, ReopenErrno: errnoENOENT}
	if !good.isExpected(content) {
		t.Error("the expected removal was refused")
	}
	for name, change := range map[string]func(*removal){
		"no busy flag":                            func(r *removal) { r.RemoveFlags = &none },
		"the key is gone at once":                 func(r *removal) { r.BusyStatus = keyAbsent },
		"the open file is not readable":           func(r *removal) { r.HeldErrno = errnoENOKEY },
		"the open file has other content":         func(r *removal) { r.Held = "00" },
		"the other file fails for another reason": func(r *removal) { r.OtherErrno = errnoEACCES },
		"the key is not gone at the end":          func(r *removal) { r.FinalStatus = keyIncompletelyRemoved },
		"the file opens again":                    func(r *removal) { r.ReopenErrno = 0 },
	} {
		wrong := good
		change(&wrong)
		if wrong.isExpected(content) {
			t.Errorf("accepted: %s", name)
		}
	}
}

func TestLockedError(t *testing.T) {
	f := newFiles(t)
	name := func(s string) string { return hex.EncodeToString([]byte(s)) }
	good := func() listing {
		l := listing{Lookups: map[string]int{}, Entries: []entry{
			{Name: name("Aq1"), Mode: typeFile | 0o600, Errno: errnoENOKEY},
			{Name: name("Bq2"), Mode: typeFile | 0o600, Errno: errnoENOKEY},
			{Name: name("Cq3"), Mode: typeSymlink | 0o777, Target: name("Dq4")},
			{Name: name("Eq5"), Mode: typeDir | 0o755},
		}}
		for _, n := range f.names() {
			l.Lookups[n] = errnoENOENT
		}
		return l
	}
	if err := good().lockedError(f); err != nil {
		t.Error(err)
	}
	for name_, change := range map[string]func(*listing){
		"an entry is missing":   func(l *listing) { l.Entries = l.Entries[1:] },
		"a name is readable":    func(l *listing) { l.Entries[3].Name = name(f.subdirectory) },
		"a file opens":          func(l *listing) { l.Entries[0].Errno = 0 },
		"a target is readable":  func(l *listing) { l.Entries[2].Target = name(f.target) },
		"a lookup succeeds":     func(l *listing) { l.Lookups[f.first] = 0 },
		"a lookup was not made": func(l *listing) { delete(l.Lookups, f.link) },
	} {
		l := good()
		change(&l)
		if l.lockedError(f) == nil {
			t.Errorf("accepted: %s", name_)
		}
	}
}

func TestMetadataError(t *testing.T) {
	file := entry{Mode: typeFile | 0o600, Size: 4096, MtimeNS: 42}
	if err := file.metadataError(kernelPath, file); err != nil {
		t.Error(err)
	}
	for name, change := range map[string]func(*entry){
		"mode": func(e *entry) { e.Mode++ }, "mtime": func(e *entry) { e.MtimeNS++ }, "size": func(e *entry) { e.Size-- },
	} {
		locked := file
		change(&locked)
		if file.metadataError(kernelPath, locked) == nil {
			t.Errorf("accepted another %s", name)
		}
	}
	link := entry{Mode: typeSymlink | 0o777, Size: 39}
	encoded := link
	encoded.Size = 96
	if link.metadataError(kernelPath, encoded) != nil || link.metadataError(fusePath, link) != nil ||
		link.metadataError(kernelPath, link) == nil || link.metadataError(fusePath, encoded) == nil {
		t.Error("wrong size of the symlink without the key")
	}
}
