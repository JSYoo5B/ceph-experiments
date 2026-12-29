package optimized_ec_deferred_create_short_pg_temp_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/testcontainers/testcontainers-go"
)

const (
	filler, plain, optimized = "tc-filler", "tc-plain", "tc-optimized"
	groups                   = 16
	// limit is above the groups that osd.0 has without the filler and below those
	// that it has with it.
	limit = "24"
)

// TestDeferredCreate reports whether daemons abort when an OSD resumes the creation
// of placement groups in an EC pool with optimizations.
func TestDeferredCreate(t *testing.T) {
	// Given a cluster in which osd.0 withheld the creation of groups in an EC pool
	// without optimizations until another pool was deleted, and then created them.
	lab := harness.Start(t)
	lab.Exec("ceph", "config", "set", "mon", "mon_allow_pool_delete", "true")
	lab.Exec("ceph", "osd", "erasure-code-profile", "set", "tc-k2m1", "k=2", "m=1", "crush-failure-domain=osd")
	before := deferCreate(t, lab, plain)
	lab.Exec("ceph", "osd", "pool", "delete", plain, plain, "--yes-i-really-really-mean-it")

	// When the same happens with an EC pool that has the optimizations.
	lab.Exec("ceph", "config", "set", "mon", "osd_pool_default_flag_ec_optimizations", "true")
	after := deferCreate(t, lab, optimized)

	// Then daemons of an affected version abort, because osd.0 asks for a temporary
	// acting set that is shorter than the pool is wide. With a fixed version all
	// groups become active.
	lab.Report(judge(before, after))
}

// deferCreate creates the EC pool while osd.0 has more groups than it may have,
// makes room for them and returns the outcome.
func deferCreate(t *testing.T, lab *harness.Lab, pool string) outcome {
	t.Helper()
	setLimit(t, lab, "250")
	lab.Exec("ceph", "osd", "pool", "create", filler, "64", "64", "replicated", "--size", "3", "--autoscale-mode", "off")
	waitActive(t, lab, filler, 64)
	setLimit(t, lab, limit)

	lab.Exec("ceph", "osd", "pool", "create", pool, fmt.Sprint(groups), fmt.Sprint(groups), "erasure", "tc-k2m1", "--autoscale-mode", "off")
	flag := harness.Decode[struct {
		Enabled bool `json:"allow_ec_optimizations"`
	}](t, lab.Exec("ceph", "osd", "pool", "get", pool, "allow_ec_optimizations", "--format", "json"))
	if flag.Enabled != (pool == optimized) {
		t.Fatalf("condition not established: the optimizations of %s are %t", pool, flag.Enabled)
	}
	o := outcome{Withheld: waitWithheld(t, lab, pool)}
	lab.Exec("ceph", "osd", "pool", "delete", filler, filler, "--yes-i-really-really-mean-it")

	for deadline := time.Now().Add(3 * time.Minute); time.Now().Before(deadline); time.Sleep(time.Second) {
		if o.Daemons = readDaemons(t, lab); len(ended(o.Daemons)) > 0 {
			// Others can follow, and an aborting daemon writes its report last.
			time.Sleep(30 * time.Second)
			o.Daemons = readDaemons(t, lab)
			break
		}
		if o.Active = countActive(t, lab, pool); o.Active == groups {
			break
		}
	}
	t.Logf("%s: %d groups withheld, %d active", pool, o.Withheld, o.Active)
	for name, d := range o.Daemons {
		t.Logf("%s: %+v", name, d)
	}
	return o
}

// setLimit sets how many placement groups osd.0 may have and waits until it knows.
func setLimit(t *testing.T, lab *harness.Lab, groups string) {
	t.Helper()
	lab.Exec("ceph", "config", "set", "osd.0", "osd_max_pg_per_osd_hard_ratio", "1")
	lab.Exec("ceph", "config", "set", "osd.0", "mon_max_pg_per_osd", groups)
	_, err := harness.Poll(lab.Ctx, time.Minute, 30*time.Second, time.Second, func(context.Context) (string, bool, error) {
		value := harness.Decode[map[string]string](t, lab.Exec("ceph", "tell", "osd.0", "config", "get", "mon_max_pg_per_osd"))["mon_max_pg_per_osd"]
		return value, value == groups, nil
	})
	if err != nil {
		t.Fatalf("condition not established: the limit of osd.0: %v", err)
	}
}

func waitActive(t *testing.T, lab *harness.Lab, pool string, want int) {
	t.Helper()
	_, err := harness.Poll(lab.Ctx, 3*time.Minute, time.Minute, time.Second, func(context.Context) (int, bool, error) {
		n := countActive(t, lab, pool)
		return n, n == want, nil
	})
	if err != nil {
		t.Fatalf("condition not established: the groups of %s: %v", pool, err)
	}
}

// countActive counts the groups of the pool that are active and clean. It is 0 if
// the cluster gives no answer.
func countActive(t *testing.T, lab *harness.Lab, pool string) int {
	t.Helper()
	result, err := lab.Cluster.RunNativeCommand(lab.Ctx, lab.Client, ceph.NativeCommand{
		Argv: []string{"ceph", "pg", "ls-by-pool", pool, "--format", "json"}, Timeout: 30 * time.Second, MaxStdout: 1 << 20, MaxStderr: 16 << 10, Label: "pg",
	})
	if err != nil && !(result.TimedOut && errors.Is(err, ceph.ErrNativeCommandIncomplete)) {
		t.Fatal(err)
	}
	if result.TimedOut || result.ExitCode != 0 {
		t.Logf("no list of groups: exit code %d, timeout %t", result.ExitCode, result.TimedOut)
		return 0
	}
	var list struct {
		Stats []struct {
			State string `json:"state"`
		} `json:"pg_stats"`
	}
	if err := json.Unmarshal([]byte(result.Stdout), &list); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, group := range list.Stats {
		if group.State == "active+clean" {
			n++
		}
	}
	return n
}

// waitWithheld waits until osd.0 reports groups of the pool that it does not
// create, and returns their number after another ten seconds.
func waitWithheld(t *testing.T, lab *harness.Lab, pool string) int {
	t.Helper()
	id := harness.Decode[[]struct {
		ID int `json:"pool_id"`
	}](t, lab.Exec("ceph", "osd", "pool", "stats", pool, "--format", "json"))[0].ID
	count := func() int {
		osds, err := lab.Cluster.OSDs(lab.Ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, osd := range osds {
			if osd.ID == 0 {
				return withheld(readLog(t, lab, osd), id)
			}
		}
		t.Fatal("no container has osd.0")
		return 0
	}
	for deadline := time.Now().Add(time.Minute); count() == 0; time.Sleep(time.Second) {
		if time.Now().After(deadline) {
			t.Fatalf("condition not established: osd.0 withholds no group of %s", pool)
		}
	}
	time.Sleep(10 * time.Second)
	return count()
}

// readDaemons reads the state and the log of the monitors and OSDs. The daemon is
// the first process of its container, so the container stops with it.
func readDaemons(t *testing.T, lab *harness.Lab) map[string]daemon {
	t.Helper()
	mons, err := lab.Cluster.Monitors(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	daemons := map[string]daemon{}
	for _, m := range mons {
		daemons["mon."+m.DaemonName] = readDaemon(t, lab, m)
	}
	for _, osd := range osds {
		daemons[fmt.Sprintf("osd.%d", osd.ID)] = readDaemon(t, lab, osd)
	}
	return daemons
}

func readDaemon(t *testing.T, lab *harness.Lab, c testcontainers.Container) daemon {
	t.Helper()
	state, err := c.State(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	if state.Running {
		return daemon{Running: true}
	}
	return daemon{Crash: crashReport(readLog(t, lab, c))}
}

func readLog(t *testing.T, lab *harness.Lab, c testcontainers.Container) string {
	t.Helper()
	logs, err := c.Logs(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	log, err := io.ReadAll(logs)
	if err := errors.Join(err, logs.Close()); err != nil {
		t.Fatal(err)
	}
	return strings.ToValidUTF8(string(log), "")
}
