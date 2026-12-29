package gc_max_objs_live_increase_crash_test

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

// TestRaiseGCMaxObjs reports whether garbage collection crashes a running
// gateway after rgw_gc_max_objs is raised.
func TestRaiseGCMaxObjs(t *testing.T) {
	// Given a gateway that started with the default of 32 shards and collects the
	// tail of a deleted object.
	lab := harness.Start(t)
	// The bucket goes with the cluster: a crashed gateway cannot purge it.
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket, nil, nil), http.StatusOK)
	uploadAndDelete(t, lab)
	if g := waitCollected(t, lab); !g.collected() {
		t.Fatalf("control not established: garbage collection with 32 shards: %+v", g)
	}

	// When the option is raised without a restart and another object is deleted.
	uploadAndDelete(t, lab)
	lab.Exec("ceph", "config", "set", "client", "rgw_gc_max_objs", "128")
	// A fixed gateway keeps the old number until a restart. The monitors send all
	// options together, so a later one shows that it got the change.
	lab.Exec("ceph", "config", "set", "client", "rgw_list_buckets_max_chunk", "999")
	waitOption(t, lab, "rgw_list_buckets_max_chunk", "999")
	g := waitCollected(t, lab)

	// Then an affected gateway crashes in the next pass, and a fixed one collects
	// the tail. With a restart after the change both collect.
	symptoms, err := judge(g)
	restart(t, lab)
	waitOption(t, lab, "rgw_gc_max_objs", "128")
	uploadAndDelete(t, lab)
	if g := waitCollected(t, lab); g.Tails != 0 || !g.Running {
		t.Fatalf("control not established: garbage collection with 128 shards after a restart: %+v", g)
	}
	lab.Report(symptoms, err)
}

// uploadAndDelete uploads an object with two parts and deletes it. Its data stays
// in the pool until garbage collection.
func uploadAndDelete(t *testing.T, lab *harness.Lab) {
	t.Helper()
	part := bytes.Repeat([]byte("x"), 5<<20)
	harness.S3Multipart(t, lab.Ctx, lab.S3, bucket+"/object", nil, part, part)
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodDelete, bucket+"/object", nil, nil), http.StatusNoContent)
	if n := tails(lab.Exec("rados", "--pool", "default.rgw.buckets.data", "ls")); n == 0 {
		t.Fatal("condition not established: the deleted object has no data left for garbage collection")
	}
}

// waitOption waits until the running gateway has the value of the option.
// An affected gateway may crash before it answers.
func waitOption(t *testing.T, lab *harness.Lab, name, want string) {
	t.Helper()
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
		t.Fatalf("condition not established: the gateway does not have %s %s: %v", name, want, err)
	}
}

// waitCollected waits at most two minutes until the data pool is empty and one
// more pass had time to end, or until the gateway ended.
func waitCollected(t *testing.T, lab *harness.Lab) gateway {
	t.Helper()
	var g gateway
	var emptySince time.Time
	for deadline := time.Now().Add(2 * time.Minute); time.Now().Before(deadline); time.Sleep(time.Second) {
		state, err := lab.Gateway.State(lab.Ctx)
		if err != nil {
			t.Fatal(err)
		}
		g.Running = state.Running
		g.Tails = tails(lab.Exec("rados", "--pool", "default.rgw.buckets.data", "ls"))
		if g.Tails > 0 {
			emptySince = time.Time{}
		} else if emptySince.IsZero() {
			emptySince = time.Now()
		}
		if !g.Running || g.Tails == 0 && time.Since(emptySince) > 15*time.Second {
			break
		}
	}
	logs, err := lab.Gateway.Logs(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	log, err := io.ReadAll(logs)
	if err := errors.Join(err, logs.Close()); err != nil {
		t.Fatal(err)
	}
	g.Crash = crashReport(string(log))
	t.Logf("gateway running %t, %d objects in the data pool, crash report:\n%s", g.Running, g.Tails, g.Crash)
	return g
}

// restart starts the gateway again, after a stop if it still runs.
func restart(t *testing.T, lab *harness.Lab) {
	t.Helper()
	grace := 10 * time.Second
	if err := lab.Gateway.Stop(lab.Ctx, &grace); err != nil {
		t.Fatal(err)
	}
	if err := lab.Gateway.Start(lab.Ctx); err != nil {
		t.Fatal(err)
	}
	lab.S3 = lab.S3Client(lab.Gateway)
}
