package harness

import (
	"context"
	"testing"

	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/testcontainers/testcontainers-go"
)

// NewRBDCluster waits for a clean, single-replica cluster and returns its
// client from the same image.
func NewRBDCluster(t *testing.T, ctx context.Context, image string) (*ceph.Container, testcontainers.Container) {
	t.Helper()
	return newCleanCluster(t, ctx, image, 1)
}

// NewRBDAdminClient uses one replica for metadata and enough OSDs for the
// experiment's data layout. It waits for clean PGs, so that commands can follow.
func NewRBDAdminClient(t *testing.T, ctx context.Context, image string, osds int, pools ...ceph.PoolConfig) testcontainers.Container {
	t.Helper()
	_, client := newCleanCluster(t, ctx, image, osds, pools...)
	return client
}

func newCleanCluster(t *testing.T, ctx context.Context, image string, osds int, pools ...ceph.PoolConfig) (*ceph.Container, testcontainers.Container) {
	t.Helper()
	cfg := ceph.ClusterConfig{}.WithOSDCount(osds).WithPoolDefaults(1, 1)
	if len(pools) > 0 {
		cfg = cfg.WithPools(pools...)
	}
	cluster, client := NewSingleImageCluster(t, ceph.Run, image, ceph.WithClusterConfig(cfg))
	observer, err := ceph.Observe(cluster)
	if err != nil {
		t.Fatal(err)
	}
	if err := observer.WaitForClean(ctx); err != nil {
		t.Fatal(err)
	}
	t.Log(ExecOutput(t, ctx, client, "ceph", "--version"))
	return cluster, client
}
