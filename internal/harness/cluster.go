// Package harness holds the fixture helpers that experiments share. A helper
// used by one experiment stays in that experiment's directory.
package harness

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	ceph "github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/exec"
	"github.com/testcontainers/testcontainers-go/wait"
)

// ClusterRun is ceph.Run or a service package's Run.
type ClusterRun func(context.Context, string, ...testcontainers.ContainerCustomizer) (*ceph.Container, error)

// NewSingleImageCluster starts a cluster with run and attaches an
// administrative client, both from image, and removes them when t ends. An
// experiment's result names one image, so every command it runs has to come
// from that build.
func NewSingleImageCluster(t *testing.T, run ClusterRun, image string, opts ...testcontainers.ContainerCustomizer) (*ceph.Container, testcontainers.Container) {
	t.Helper()
	cluster, err := run(t.Context(), image, opts...)
	if cluster != nil {
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			if err := cluster.Terminate(ctx); err != nil {
				t.Errorf("terminate cluster: %v", err)
			}
		})
	}
	if err != nil {
		t.Fatal(err)
	}
	client, err := testcontainers.Run(t.Context(), image, cluster.WithClient(),
		ceph.WithIdleEntrypoint(),
		testcontainers.WithWaitStrategy(wait.ForExec([]string{"ceph", "--connect-timeout", "5", "status"})),
	)
	if client != nil {
		testcontainers.CleanupContainer(t, client)
	}
	if err != nil {
		t.Fatal(err)
	}
	return cluster, client
}

// ExecOutput runs args in ctr for at most three minutes and returns its
// trimmed output. A nonzero exit fails the test.
func ExecOutput(t *testing.T, ctx context.Context, ctr testcontainers.Container, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	code, out, err := execContainer(ctx, ctr, args...)
	if err != nil {
		t.Fatal(err)
	}
	if code != 0 {
		t.Fatalf("%q exited %d: %s", args, code, out)
	}
	return strings.TrimSpace(out)
}

func execContainer(ctx context.Context, ctr testcontainers.Container, args ...string) (int, string, error) {
	code, reader, err := ctr.Exec(ctx, args, exec.Multiplexed())
	if err != nil {
		return code, "", fmt.Errorf("exec %q: %w", args, err)
	}
	out, err := io.ReadAll(reader)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return code, string(out), fmt.Errorf("read %q: %w", args, err)
	}
	return code, string(out), nil
}
