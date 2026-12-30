package ec_pool_reuses_stale_crush_rule_test

import (
	"context"
	_ "embed"
	"fmt"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// writeObject writes one object and reports whether it got an answer.
//
//go:embed write.py
var writeObject string

// TestStaleCRUSHRule reports whether a new erasure coded pool gets the CRUSH rule
// of a deleted pool with the same name instead of the one of its profile.
func TestStaleCRUSHRule(t *testing.T) {
	// Given three OSDs on one host, a profile that needs three hosts and one that
	// needs three OSDs. A pool with the second one serves I/O.
	lab := harness.Start(t)
	// Each OSD is a CRUSH host of its own after its start.
	for _, osd := range []string{"osd.0", "osd.1", "osd.2"} {
		lab.Exec("ceph", "osd", "crush", "set", osd, "1.0", "root=default", "host=tc-host")
	}
	for _, domain := range []string{"host", "osd"} {
		lab.Exec("ceph", "osd", "erasure-code-profile", "set", "by-"+domain, "k=2", "m=1", "crush-failure-domain="+domain)
	}
	if p := createPool(t, lab, "control", "by-osd"); !p.works() {
		t.Fatalf("control not established: a new name with the profile for OSDs: %+v", p)
	}

	// When a pool with the profile for hosts is deleted and its name is used again
	// with the profile for OSDs.
	if p := createPool(t, lab, "again", "by-host"); p.Domain != "host" || p.Written {
		t.Fatalf("condition not established: a pool with the profile for hosts: %+v", p)
	}
	lab.Exec("ceph", "config", "set", "mon", "mon_allow_pool_delete", "true")
	lab.Exec("ceph", "osd", "pool", "delete", "again", "again", "--yes-i-really-really-mean-it")
	p := createPool(t, lab, "again", "by-osd")

	// Then an affected version uses the old rule and the pool cannot serve a
	// write, and a fixed one uses a rule of the new profile.
	lab.Report(judge(p))
}

// createPool creates a pool with profile, reads its CRUSH rule, waits at most a
// minute until its placement groups are active and writes an object.
func createPool(t *testing.T, lab *harness.Lab, name, profile string) pool {
	t.Helper()
	lab.Exec("ceph", "osd", "pool", "create", name, "8", "8", "erasure", profile)
	lab.Exec("ceph", "osd", "pool", "application", "enable", name, "rados")
	type ruleName struct {
		Rule string `json:"crush_rule"`
	}
	r := harness.Decode[ruleName](t, lab.Exec("ceph", "osd", "pool", "get", name, "crush_rule", "--format", "json"))
	p := pool{Domain: failureDomain(lab.Exec("ceph", "osd", "crush", "rule", "dump", r.Rule, "--format", "json"))}
	states := waitActive(t, lab, name)
	p.Active = allActive(states)
	p.Written = harness.Decode[bool](t, lab.Python(writeObject, name))
	t.Logf("%s with %s: rule %s, %+v, placement groups %q", name, profile, r.Rule, p, states)
	return p
}

// waitActive waits at most a minute until all placement groups of the pool are
// active and returns the states that it read last. Without active ones the wait
// must take the whole minute and end with a list of them, so that a list that could
// not be read does not look like inactive ones.
func waitActive(t *testing.T, lab *harness.Lab, name string) []string {
	t.Helper()
	const bound, fresh = time.Minute, 10 * time.Second
	var states []string
	var read time.Time
	started := time.Now()
	polled, err := harness.Poll(lab.Ctx, bound, 20*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		// A warning on the standard error must not mix with the document.
		code, out, err := harness.ExecCombined(ctx, lab.Client, "sh", "-c", `exec "$0" "$@" 2>/dev/null`, "ceph", "pg", "ls-by-pool", name, "--format", "json")
		if err != nil {
			return "", false, err
		}
		if code != 0 {
			return fmt.Sprintf("exit code %d: %s", code, out), false, nil
		}
		// A new pool can have no placement groups yet.
		found, err := pgStates(string(out))
		if err != nil {
			return err.Error(), false, nil
		}
		states, read = found, time.Now()
		return "", allActive(states), nil
	})
	if lab.Ctx.Err() != nil {
		t.Fatal(lab.Ctx.Err())
	}
	if err != nil && (time.Since(started) < bound || time.Since(read) > fresh) {
		t.Fatalf("the placement groups of %s cannot be read: %v; last answer %q", name, err, polled.Value)
	}
	return states
}
