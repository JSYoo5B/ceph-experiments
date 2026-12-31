package indexless_bucket_quota_sync_assert

import (
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// gateway is what the gateway shows after an upload.
type gateway struct {
	Running bool
	// Synced tells whether the quota thread has reached the bucket.
	Synced bool
	// Assertion is the first failed assertion in the log, if it has one.
	Assertion string
}

// assertsIndex reports whether the assertion is the one about the index of a bucket.
func (g gateway) assertsIndex() bool {
	return strings.Contains(g.Assertion, "num_shards(") && strings.HasSuffix(g.Assertion, "index.type == BucketIndexType::Normal")
}

func requireSyncedAndRunning(t *testing.T, g gateway) {
	t.Helper()
	if !g.Running || !g.Synced || g.Assertion != "" {
		t.Fatalf("control not established: the gateway after an upload into the bucket with an index: %+v", g)
	}
}

func requireSynced(t *testing.T, g gateway) {
	t.Helper()
	if !g.Synced {
		t.Fatalf("condition not established: the quota thread did not reach the bucket: %+v", g)
	}
}

// restartGateway starts the gateway again, which reads the placement at its start.
func restartGateway(lab *harness.Lab) {
	lab.T.Helper()
	grace := 10 * time.Second
	if err := lab.Gateway.Stop(lab.Ctx, &grace); err != nil {
		lab.T.Fatal(err)
	}
	if err := lab.Gateway.Start(lab.Ctx); err != nil {
		lab.T.Fatal(err)
	}
	lab.S3 = lab.S3Client(lab.Gateway)
}

// waitForQuotaThread waits until the quota thread has reached the bucket, at most a minute,
// and then ten seconds, five times its interval.
func waitForQuotaThread(lab *harness.Lab, bucket string) gateway {
	lab.T.Helper()
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(time.Second) {
		if g := readGateway(lab, bucket); g.Synced || !g.Running {
			break
		}
	}
	time.Sleep(10 * time.Second)
	g := readGateway(lab, bucket)
	lab.T.Logf("the gateway after the quota thread reached %s: %+v", bucket, g)
	return g
}

func readGateway(lab *harness.Lab, bucket string) gateway {
	lab.T.Helper()
	state, err := lab.Gateway.State(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	logs, err := lab.Gateway.Logs(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	log, err := io.ReadAll(logs)
	if err := errors.Join(err, logs.Close()); err != nil {
		lab.T.Fatal(err)
	}
	return gateway{Running: state.Running, Synced: synced(string(log), bucket), Assertion: failedAssertion(string(log))}
}

// synced reports whether the log says that the quota thread handles the bucket. The line
// names the user, from Squid on as the owner.
func synced(log, bucket string) bool {
	for line := range strings.Lines(log) {
		if strings.Contains(line, "BucketsSyncThread: sync ") && strings.Contains(line, " bucket=:"+bucket+"[") {
			return true
		}
	}
	return false
}

// failedAssertion returns the function and the condition of the first failed assertion in
// the log of a daemon. It is empty without one.
func failedAssertion(log string) string {
	lines := strings.Split(log, "\n")
	for i, line := range lines {
		if _, condition, found := strings.Cut(line, "FAILED ceph_assert("); found {
			function := ""
			if i > 0 {
				_, function, _ = strings.Cut(lines[i-1], "In function '")
				function, _, _ = strings.Cut(function, "'")
			}
			return function + ": " + strings.TrimSuffix(strings.TrimSpace(condition), ")")
		}
	}
	return ""
}
