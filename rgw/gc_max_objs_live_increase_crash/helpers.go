package gc_max_objs_live_increase_crash

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "/tc-gc"

// createBucket creates the bucket, which goes with the cluster: a crashed gateway cannot
// purge it.
func createBucket(lab *harness.Lab) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket, nil, nil), http.StatusOK)
}

// uploadAndDelete uploads an object with two parts and deletes it. Its data stays in the pool
// until garbage collection.
func uploadAndDelete(lab *harness.Lab) {
	lab.T.Helper()
	part := bytes.Repeat([]byte("x"), 5<<20)
	harness.S3Multipart(lab.T, lab.Ctx, lab.S3, bucket+"/object", nil, part, part)
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodDelete, bucket+"/object", nil, nil), http.StatusNoContent)
	if dataObjects(lab) == 0 {
		lab.T.Fatal("condition not established: the deleted object has no data left for garbage collection")
	}
}

// dataObjects returns the number of RADOS objects in the data pool.
func dataObjects(lab *harness.Lab) int {
	lab.T.Helper()
	return len(strings.Fields(lab.Exec("rados", "--pool", "default.rgw.buckets.data", "ls")))
}

// waitOption waits until the running gateway has the value of the option, or until the
// gateway ended. An affected one may crash before it answers.
func waitOption(lab *harness.Lab, name, want string) {
	lab.T.Helper()
	_, err := harness.Poll(lab.Ctx, time.Minute, 20*time.Second, 200*time.Millisecond, func(ctx context.Context) (string, bool, error) {
		state, err := lab.Gateway.State(ctx)
		if err != nil || !state.Running {
			return "", true, err
		}
		_, out, err := harness.ExecCombined(ctx, lab.Gateway, "sh", "-c", `for s in /var/run/ceph/*.asok; do ceph --admin-daemon "$s" config get `+name+`; done`)
		if err != nil {
			// The gateway can end during the command.
			return err.Error(), false, nil
		}
		return string(out), strings.Contains(string(out), `"`+want+`"`), nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the gateway does not have %s %s: %v", name, want, err)
	}
}

// restartGateway starts the gateway again, after a stop if it still runs.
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

// gateway is what the gateway showed after the deletion of an object.
type gateway struct {
	Running bool
	// Left is the number of objects in the data pool.
	Left int
	// Crash is the report of the signal that ended the gateway, if its log has one.
	Crash string
}

func (g gateway) collected() bool { return g == gateway{Running: true} }

// crashedInGC tells whether a signal ended the gateway in garbage collection. The access
// behind the end of an array is undefined, so the signal can be a segmentation fault or an
// abort.
func (g gateway) crashedInGC() bool {
	crashed := strings.HasPrefix(g.Crash, "*** Caught signal (Segmentation fault) **") ||
		strings.HasPrefix(g.Crash, "*** Caught signal (Aborted) **")
	return !g.Running && crashed && strings.Contains(g.Crash, "RGWGC")
}

// waitCollected waits at most two minutes until the data pool is empty and one more pass of
// garbage collection had time to end, or until the gateway ended.
func waitCollected(lab *harness.Lab) gateway {
	lab.T.Helper()
	var g gateway
	var emptySince time.Time
	for deadline := time.Now().Add(2 * time.Minute); time.Now().Before(deadline); time.Sleep(time.Second) {
		state, err := lab.Gateway.State(lab.Ctx)
		if err != nil {
			lab.T.Fatal(err)
		}
		g.Running = state.Running
		g.Left = dataObjects(lab)
		if g.Left > 0 {
			emptySince = time.Time{}
		} else if emptySince.IsZero() {
			emptySince = time.Now()
		}
		if !g.Running || g.Left == 0 && time.Since(emptySince) > 15*time.Second {
			break
		}
	}
	g.Crash = crashReport(gatewayLog(lab))
	lab.T.Logf("gateway running %t, %d objects in the data pool, crash report:\n%s", g.Running, g.Left, g.Crash)
	return g
}

func gatewayLog(lab *harness.Lab) string {
	lab.T.Helper()
	logs, err := lab.Gateway.Logs(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	log, err := io.ReadAll(logs)
	if err := errors.Join(err, logs.Close()); err != nil {
		lab.T.Fatal(err)
	}
	return string(log)
}

// crashReport returns the report of the signal handler of the daemon with its backtrace. It
// is empty without one.
func crashReport(log string) string {
	_, report, found := strings.Cut(log, "*** Caught signal ")
	if !found {
		return ""
	}
	report, _, _ = strings.Cut(report, " NOTE: ")
	return "*** Caught signal " + report
}

func requireCollected(t *testing.T, g gateway) {
	t.Helper()
	if !g.collected() {
		t.Fatalf("control not established: garbage collection with 32 shards: %+v", g)
	}
}

// requireCollectedAfterRestart ignores the crash report, because the log also has the time
// before the restart.
func requireCollectedAfterRestart(t *testing.T, g gateway) {
	t.Helper()
	if g.Left != 0 || !g.Running {
		t.Fatalf("control not established: garbage collection with 128 shards after a restart: %+v", g)
	}
}
