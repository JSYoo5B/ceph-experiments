package ec_pool_reuses_stale_crush_rule_test

import (
	"context"
	_ "embed"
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
	_, err := harness.Poll(lab.Ctx, time.Minute, 20*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.Client, "ceph", "pg", "ls-by-pool", name, "--format", "json")
		if err != nil || code != 0 {
			return string(out), false, err
		}
		p.Active = allActive(string(out))
		return string(out), p.Active, nil
	})
	if lab.Ctx.Err() != nil {
		t.Fatal(lab.Ctx.Err())
	}
	p.Written = harness.Decode[bool](t, lab.Python(writeObject, name))
	t.Logf("%s with %s: rule %s, %+v (%v)", name, profile, r.Rule, p, err)
	return p
}
