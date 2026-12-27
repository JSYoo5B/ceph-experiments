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
	cluster, client := NewSingleImageCluster(t, ceph.Run, image, ceph.WithClusterConfig(ceph.ClusterConfig{}.WithOSDCount(1).WithPoolDefaults(1, 1)))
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
