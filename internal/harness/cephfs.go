package harness

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/cephfs"
	"github.com/testcontainers/testcontainers-go"
)

// CEPHFSRun adapts cephfs.Run to ClusterRun, preserving partial clusters for cleanup.
func CEPHFSRun(ctx context.Context, image string, opts ...testcontainers.ContainerCustomizer) (*ceph.Container, error) {
	c, err := cephfs.Run(ctx, image, opts...)
	if c == nil {
		return nil, err
	}
	return c.Container, err
}

// FunctionalOSDConfig skips the startup benchmark on disposable OSDs.
func FunctionalOSDConfig(t *testing.T) testcontainers.ContainerCustomizer {
	t.Helper()
	config := filepath.Join(t.TempDir(), "functional-osd.conf")
	if err := os.WriteFile(config, []byte("[osd]\nosd_mclock_skip_benchmark = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return ceph.WithConfigFile(config)
}
