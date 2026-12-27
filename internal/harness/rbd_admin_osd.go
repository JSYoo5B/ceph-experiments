package harness

import (
	"context"
	"testing"

	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/testcontainers/testcontainers-go"
)

// NewRBDAdminClient uses one replica for metadata and enough OSDs for
// the experiment's data layout. Wait for clean PGs before issuing commands.
func NewRBDAdminClient(t *testing.T, ctx context.Context, image string, osds int, pools ...ceph.PoolConfig) testcontainers.Container {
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
	return client
}
