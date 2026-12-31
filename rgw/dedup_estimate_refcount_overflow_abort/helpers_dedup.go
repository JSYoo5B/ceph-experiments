package dedup_estimate_refcount_overflow_abort

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// statistics is the part of radosgw-admin dedup stats that the test reads.
type statistics struct {
	Completed bool `json:"completed"`
	MD5       struct {
		Main struct {
			Loaded     int `json:"Loaded objects"`
			Duplicates int `json:"Duplicate Obj"`
		} `json:"main"`
	} `json:"md5_stats"`
}

// observation has the state of the gateway and of the estimate. Crash is the failed
// assertion in the log of a gateway that has stopped.
type observation struct {
	Running, Ended     bool
	Loaded, Duplicates int
	Crash              string
}

// estimate starts an estimate and waits until it has ended with all objects, or until the
// gateway has stopped.
func estimate(lab *harness.Lab, objects int) observation {
	t := lab.T
	t.Helper()
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "dedup", "estimate")
	last, err := harness.Poll(lab.Ctx, 5*time.Minute, time.Minute, 2*time.Second, func(ctx context.Context) (observation, bool, error) {
		state, err := lab.Gateway.State(ctx)
		if err != nil || !state.Running {
			return observation{}, true, err
		}
		stats := harness.Decode[statistics](t, lab.Exec("radosgw-admin", "dedup", "stats"))
		o := observation{Running: true, Ended: stats.Completed && stats.MD5.Main.Loaded == objects, Loaded: stats.MD5.Main.Loaded, Duplicates: stats.MD5.Main.Duplicates}
		return o, o.Ended, nil
	})
	o := last.Value
	t.Logf("estimate of %d objects: %+v, %v", objects, o, err)
	if !o.Running {
		logs, err := lab.Gateway.Logs(lab.Ctx)
		if err != nil {
			t.Fatal(err)
		}
		log, err := io.ReadAll(logs)
		if err := errors.Join(err, logs.Close()); err != nil {
			t.Fatal(err)
		}
		o.Crash = crashReport(string(log))
	}
	return o
}

// crashReport returns the failed assertion that ended a daemon. It is empty if log does
// not end in an abort.
func crashReport(log string) string {
	_, after, found := strings.Cut(log, "FAILED ceph_assert(")
	if !found || !strings.Contains(after, "*** Caught signal (Aborted) **") {
		return ""
	}
	condition, _, _ := strings.Cut(after, "\n")
	return strings.TrimSuffix(strings.TrimSpace(condition), ")")
}

func requireCounted(t *testing.T, o observation) {
	t.Helper()
	if !o.Ended || !o.Running || o.Duplicates == 0 {
		t.Fatalf("control not established: %+v", o)
	}
}
