package fscrypt

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/testcontainers/testcontainers-go"
)

// The two ways to mount CephFS: the client in the Linux kernel and ceph-fuse.
const (
	kernelPath = "kernel"
	fusePath   = "fuse"
)

// Errno values of Linux on x86_64 and arm64.
const (
	errnoENOENT     = 2
	errnoEACCES     = 13
	errnoEINVAL     = 22
	errnoENOTTY     = 25
	errnoENOSYS     = 38
	errnoENODATA    = 61
	errnoEOPNOTSUPP = 95
	errnoENOKEY     = 126
)

//go:embed check_host.py
var checkHostProgram string

// host is what a container may use for a mount: the kernel and whether it has registered the
// filesystem types ceph and fuse, the ceph-fuse binary, /dev/fuse, CAP_SYS_ADMIN in the
// effective set and the security label.
type host struct {
	Kernel      string `json:"kernel"`
	Machine     string `json:"machine"`
	KernelCeph  bool   `json:"kernel_ceph"`
	KernelFuse  bool   `json:"kernel_fuse"`
	CephFuse    bool   `json:"ceph_fuse"`
	DeviceErrno *int   `json:"device_errno"`
	CapSysAdmin bool   `json:"cap_sys_admin"`
	Label       string `json:"label"`
}

// refusal names what the container lacks for a mount over path. It is nil if a mount can be
// tried.
func (h host) refusal(path string) error {
	switch {
	case path == kernelPath && !h.KernelCeph:
		return fmt.Errorf("kernel %s has not registered the ceph filesystem type (/proc/filesystems), and the test never loads a module", h.Kernel)
	case path == fusePath && !h.CephFuse:
		return fmt.Errorf("the image has no executable /usr/bin/ceph-fuse")
	case path == fusePath && !h.KernelFuse:
		return fmt.Errorf("kernel %s has not registered the fuse filesystem type (/proc/filesystems)", h.Kernel)
	case path == fusePath && h.DeviceErrno != nil:
		return fmt.Errorf("open /dev/fuse: errno %d", *h.DeviceErrno)
	case !h.CapSysAdmin:
		return fmt.Errorf("CAP_SYS_ADMIN is not in the effective set")
	}
	return nil
}

// isReference reports whether earlier runs have established the answers of this client: Linux
// 6.8.0 on x86-64 with a release of experiment.json. Its first policy query, its policy for
// an unknown key, its metadata without the key and its snapshot name without the key are
// required. The same answers of any other client are only logged.
func (h host) isReference(release string) bool {
	return h.Machine == "x86_64" && strings.HasPrefix(h.Kernel, "6.8.0-") &&
		slices.Contains([]string{"19.2.5", "20.2.4", "21.2.0"}, release)
}

// requireHost requires what both clients need from the host, in a container of its own and
// before the cluster starts.
func requireHost(t *testing.T) {
	t.Helper()
	image := experiment.Image(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	container, err := testcontainers.Run(ctx, image, ceph.WithIdleEntrypoint(), mountPrivileges(testcontainers.WithHostConfigModifier, fusePath))
	if container != nil {
		testcontainers.CleanupContainer(t, container)
	}
	if err != nil {
		t.Fatalf("CephFS requires rootful Linux Docker, CAP_SYS_ADMIN, unconfined AppArmor and /dev/fuse: %v", err)
	}
	h := harness.Decode[host](t, harness.ExecOutput(t, ctx, container, "python3", "-c", checkHostProgram))
	for _, path := range []string{kernelPath, fusePath} {
		if err := h.refusal(path); err != nil {
			t.Fatalf("no CephFS mount over %s: %v", path, err)
		}
	}
	if err := testcontainers.TerminateContainer(container); err != nil {
		t.Fatal(err)
	}
}

// mountPrivileges gives a container what a mount over path needs. The containers of the
// cluster do not get it. The type of the host configuration comes from the option of
// testcontainers, and its other fields stay as they are.
func mountPrivileges[T any](with func(func(*T)) testcontainers.CustomizeRequestOption, path string) testcontainers.CustomizeRequestOption {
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
