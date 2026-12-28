// Package harness holds the fixture helpers that experiments share. A helper
// used by one experiment stays in that experiment's directory.
package harness

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/cephfs"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

// ClusterRun is ceph.Run or a service package's Run.
type ClusterRun func(context.Context, string, ...testcontainers.ContainerCustomizer) (*ceph.Container, error)

// NewSingleImageCluster starts a cluster with run and attaches an
// administrative client, both from image, and removes them when t ends. After
// a failure it first logs the end of each cluster container's log. An
// experiment's result names one image, so every command it runs has to come
// from that build.
func NewSingleImageCluster(t *testing.T, run ClusterRun, image string, opts ...testcontainers.ContainerCustomizer) (*ceph.Container, testcontainers.Container) {
	t.Helper()
	return startCluster(t, t.Context(), run, image, opts...)
}

func newSingleImageCluster(t *testing.T, ctx context.Context, image string, opts ...testcontainers.ContainerCustomizer) (*ceph.Container, testcontainers.Container) {
	t.Helper()
	return startCluster(t, ctx, ceph.Run, image, opts...)
}

func startCluster(t *testing.T, ctx context.Context, run ClusterRun, image string, opts ...testcontainers.ContainerCustomizer) (*ceph.Container, testcontainers.Container) {
	t.Helper()
	cluster, err := run(ctx, image, opts...)
	if cluster != nil {
		t.Cleanup(func() {
			ReleaseAfterDiagnostics(t, 2*time.Minute, func(ctx context.Context) {
				LogClusterContainers(t, ctx, cluster)
			}, func(ctx context.Context) {
				if err := cluster.Terminate(ctx); err != nil {
					t.Errorf("terminate cluster: %v", err)
				}
			})
		})
	}
	if err != nil {
		t.Fatal(err)
	}
	client, err := testcontainers.Run(ctx, image, cluster.WithClient(),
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
// trimmed standard output, so a warning on stderr cannot change a document
// that the caller decodes. A nonzero exit fails the test with both streams.
func ExecOutput(t *testing.T, ctx context.Context, ctr testcontainers.Container, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	code, out, err := execContainer(ctx, ctr, false, args...)
	if err != nil {
		t.Fatal(err)
	}
	if code != 0 {
		t.Fatalf("%q exited %d: %s", args, code, out)
	}
	return strings.TrimSpace(out)
}

// execContainer returns both streams interleaved when combined is set.
// Otherwise it returns stdout, followed by stderr after a nonzero exit.
func execContainer(ctx context.Context, ctr testcontainers.Container, combined bool, args ...string) (int, string, error) {
	code, reader, err := ctr.Exec(ctx, args)
	if err != nil {
		return code, "", fmt.Errorf("exec %q: %w", args, err)
	}
	if reader == nil {
		return code, "", fmt.Errorf("exec %q returned no output reader", args)
	}
	var out, stderr bytes.Buffer
	errOut := &stderr
	if combined {
		errOut = &out
	}
	_, err = stdcopy.StdCopy(&out, errOut, reader)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return code, out.String(), fmt.Errorf("read %q: %w", args, err)
	}
	if code != 0 {
		out.Write(stderr.Bytes())
	}
	return code, out.String(), nil
}

// CephFSRun adapts cephfs.Run to ClusterRun, preserving partial clusters for cleanup.
func CephFSRun(ctx context.Context, image string, opts ...testcontainers.ContainerCustomizer) (*ceph.Container, error) {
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
