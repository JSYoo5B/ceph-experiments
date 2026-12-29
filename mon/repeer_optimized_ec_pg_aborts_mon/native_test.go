package repeer_optimized_ec_pg_aborts_mon_test

import (
	"errors"
	"io"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

// TestRepeerOptimizedEC reports whether "ceph pg repeer" aborts the monitors if
// the pool is erasure coded with optimizations.
func TestRepeerOptimizedEC(t *testing.T) {
	// Given two EC pools of which one has optimizations. A placement group of the
	// other one can be repeered.
	lab := harness.Start(t)
	lab.Exec("ceph", "osd", "erasure-code-profile", "set", "tc-k2m1", "k=2", "m=1", "crush-failure-domain=osd")
	for _, pool := range []string{"tc-plain", "tc-optimized"} {
		lab.Exec("ceph", "osd", "pool", "create", pool, "1", "1", "erasure", "tc-k2m1")
	}
	lab.Exec("ceph", "osd", "pool", "set", "tc-optimized", "allow_ec_optimizations", "true")
	write(t, lab, "tc-plain", "before")
	write(t, lab, "tc-optimized", "before")
	if r := run(t, lab, "ceph", "pg", "repeer", placementGroup(t, lab, "tc-plain")); r != succeeded {
		t.Fatalf("control not established: repeering without optimizations: %+v", r)
	}
	write(t, lab, "tc-plain", "after")
	if n, err := aborted(readMonitors(t, lab), 3, ""); err != nil || n > 0 {
		t.Fatalf("control not established: %d monitors ended (%v)", n, err)
	}

	// When the placement group of the optimized pool is repeered.
	r := run(t, lab, "ceph", "pg", "repeer", placementGroup(t, lab, "tc-optimized"))

	// Then an affected leader aborts, because the temporary mapping is too short,
	// and with a fixed one the placement group is active again.
	symptoms, err := judge(r, readMonitors(t, lab))
	if err == nil && len(symptoms) == 0 {
		write(t, lab, "tc-optimized", "after")
	}
	lab.Report(symptoms, err)
}

// placementGroup returns the ID of the only placement group of pool.
func placementGroup(t *testing.T, lab *harness.Lab, pool string) string {
	t.Helper()
	groups := harness.Decode[struct {
		Stats []struct {
			ID string `json:"pgid"`
		} `json:"pg_stats"`
	}](t, lab.Exec("ceph", "pg", "ls-by-pool", pool, "--format", "json")).Stats
	if len(groups) != 1 {
		t.Fatalf("%s has %d placement groups, want 1", pool, len(groups))
	}
	return groups[0].ID
}

// write requires that pool takes an object, which needs an active placement
// group.
func write(t *testing.T, lab *harness.Lab, pool, object string) {
	t.Helper()
	if r := run(t, lab, "rados", "--pool", pool, "put", object, "/etc/os-release"); r != succeeded {
		t.Fatalf("a write to %s: %+v", pool, r)
	}
}

// run runs a command that may lose its monitor. A client sends it again to the
// next one and gets no answer once the quorum is lost.
func run(t *testing.T, lab *harness.Lab, args ...string) reply {
	t.Helper()
	result, err := lab.Cluster.RunNativeCommand(lab.Ctx, lab.Client, ceph.NativeCommand{
		Argv: args, Timeout: 45 * time.Second, MaxStdout: 64 << 10, MaxStderr: 16 << 10, Label: args[1],
	})
	if err != nil && !(result.TimedOut && errors.Is(err, ceph.ErrNativeCommandIncomplete)) {
		t.Fatalf("%q: %v", args, err)
	}
	r := reply{Answered: !result.TimedOut, ExitCode: result.ExitCode}
	t.Logf("%q: %+v %s", args, r, result.Stderr)
	return r
}

// readMonitors reads the state and the log of every monitor. ceph-mon is the
// first process of its container, so the container stops with it.
func readMonitors(t *testing.T, lab *harness.Lab) []monitor {
	t.Helper()
	// An aborting monitor can need a moment to end after its report.
	time.Sleep(5 * time.Second)
	containers, err := lab.Cluster.Monitors(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	var mons []monitor
	for _, m := range containers {
		state, err := m.State(lab.Ctx)
		if err != nil {
			t.Fatal(err)
		}
		logs, err := m.Logs(lab.Ctx)
		if err != nil {
			t.Fatal(err)
		}
		log, err := io.ReadAll(logs)
		if err := errors.Join(err, logs.Close()); err != nil {
			t.Fatal(err)
		}
		mon := monitor{Running: state.Running, Crash: crashReport(string(log))}
		t.Logf("mon.%s: %+v", m.DaemonName, mon)
		mons = append(mons, mon)
	}
	return mons
}
