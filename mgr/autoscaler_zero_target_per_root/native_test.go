package autoscaler_zero_target_per_root_test

import (
	"context"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestAutoscalerSmallTarget reports whether the autoscaler fails when overlapping roots
// share a target of one PG for each OSD.
func TestAutoscalerSmallTarget(t *testing.T) {
	// Given a pool on the default root. The autoscaler works with a target of one PG for each
	// OSD, and with a target of 100 also when a second pool uses another root with the same
	// OSDs.
	lab := harness.Start(t)
	lab.Exec("ceph", "config", "set", "mgr", "mgr/pg_autoscaler/sleep_interval", "5")
	class := deviceClass(t, lab)
	createPool(lab, "tc-default")
	setTarget(lab, "1")
	// The loop uses the new interval only after the wait that it is in, of a minute by default.
	time.Sleep(65 * time.Second)
	requireWorking(t, "one root with the small target", observe(t, lab, "one root, target 1"))
	setTarget(lab, "100")
	lab.Exec("ceph", "osd", "crush", "rule", "create-replicated", "tc-class", "default", "osd", class)
	createPool(lab, "tc-class", "tc-class")
	requireWorking(t, "two roots with the large target", observe(t, lab, "two roots, target 100"))

	// When both roots share the small target.
	setTarget(lab, "1")

	// Then the autoscaler of an affected version stops at a division by zero, and the others
	// go on.
	lab.Report(judge(observe(t, lab, "two roots, target 1")))
}

func setTarget(lab *harness.Lab, pgs string) {
	lab.Exec("ceph", "config", "set", "global", "mon_target_pg_per_osd", pgs)
}

// deviceClass returns the one device class that all OSDs have.
func deviceClass(t *testing.T, lab *harness.Lab) string {
	t.Helper()
	classes := harness.Decode[[]string](t, lab.Exec("ceph", "osd", "crush", "class", "ls", "--format", "json"))
	if len(classes) != 1 {
		t.Fatalf("condition not established: the device classes are %q", classes)
	}
	return classes[0]
}

// createPool creates a pool with autoscaling and one PG, on the rule if there is one.
func createPool(lab *harness.Lab, name string, rule ...string) {
	args := append([]string{"ceph", "osd", "pool", "create", name, "1", "1", "replicated"}, rule...)
	lab.Exec(append(args, "--autoscale-mode=on")...)
	lab.Exec("ceph", "osd", "pool", "application", "enable", name, "rados")
}

func requireWorking(t *testing.T, what string, o observation) {
	t.Helper()
	if o.Status.Exit != 0 || len(o.Health) != 0 {
		t.Fatalf("control not established: %s: %+v", what, o)
	}
}

// observe gives the autoscaler half a minute for several runs of its own, or until it stops,
// and then asks for the status.
func observe(t *testing.T, lab *harness.Lab, what string) observation {
	t.Helper()
	var o observation
	var err error
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(2 * time.Second) {
		if o.Health, err = moduleErrors(lab.Exec("ceph", "health", "detail", "--format", "json")); err != nil {
			t.Fatal(err)
		}
		if len(o.Health) > 0 || time.Now().After(deadline) {
			break
		}
	}
	ctx, cancel := context.WithTimeout(lab.Ctx, time.Minute)
	defer cancel()
	code, out, err := harness.ExecCombined(ctx, lab.Client, "sh", "-c",
		`out=$("$@" 2>/tmp/err) && echo "$out" || { code=$?; cat /tmp/err; exit $code; }`, "sh",
		"ceph", "osd", "pool", "autoscale-status", "--format", "json")
	if err != nil {
		t.Fatal(err)
	}
	if o.Status, err = parseStatus(code, string(out)); err != nil {
		t.Fatal(err)
	}
	t.Logf("%s: %+v", what, o)
	return o
}
