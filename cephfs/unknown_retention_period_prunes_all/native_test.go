package unknown_retention_period_prunes_all_test

import (
	"context"
	_ "embed"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/cephfs/snapschedule"
)

var (
	//go:embed create.py
	createProgram string
	//go:embed list.py
	listProgram string
)

// TestUnknownPeriod reports whether a retention with an unknown period deletes all
// scheduled snapshots.
func TestUnknownPeriod(t *testing.T) {
	// Given two directories with old snapshots and a schedule. One has a retention that
	// keeps them.
	lab := harness.Start(t)
	enableSchedules(t, lab)
	control, unknown := schedule(t, lab, "/control"), schedule(t, lab, "/unknown")
	if code, _ := addRetention(t, lab, "/control", "n", "10"); code != 0 {
		t.Fatalf("control not established: the retention 10n: exit status %d", code)
	}

	// When the other one gets a retention whose period does not exist.
	o := observation{Answer: newAnswer(addRetention(t, lab, "/unknown", "T", "2"))}
	before := map[*snapschedule.Lease]int{control: created(t, lab, control), unknown: created(t, lab, unknown)}
	o.Control = waitRuns(t, lab, control, before[control])
	o.Unknown = waitRuns(t, lab, unknown, before[unknown])

	// Then an affected version has deleted its snapshots, and a fixed one has refused
	// the retention.
	t.Logf("%+v", o)
	lab.Report(judge(o))
}

// enableSchedules enables the module and waits until the manager has loaded it.
func enableSchedules(t *testing.T, lab *harness.Lab) {
	t.Helper()
	lab.Exec("ceph", "mgr", "module", "enable", "snap_schedule")
	out, err := harness.Poll(lab.Ctx, 3*time.Minute, time.Minute, time.Second, func(ctx context.Context) (string, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.Client, "ceph", "fs", "snap-schedule", "list", "/", "--fs", lab.FS.FilesystemName, "--format", "json")
		return string(out), code == 0, err
	})
	if err != nil {
		t.Fatalf("condition not established: the module snap_schedule: %v: %s", err, out.Value)
	}
	lab.Exec("ceph", "config", "set", "mgr", "mgr/snap_schedule/allow_m_granularity", "true")
}

// schedule creates a directory with old snapshots and gives it a schedule for every minute.
func schedule(t *testing.T, lab *harness.Lab, directory string) *snapschedule.Lease {
	t.Helper()
	lab.Python(createProgram, lab.FS.FilesystemName, directory, fmt.Sprint(old))
	lease, err := snapschedule.Add(lab.Ctx, lab.FS, snapschedule.Config{Path: directory, Repeat: "1m"})
	if err != nil {
		t.Fatal(err)
	}
	return lease
}

func addRetention(t *testing.T, lab *harness.Lab, directory, period, count string) (int, string) {
	t.Helper()
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Client, "ceph", "fs", "snap-schedule", "retention", "add", directory, period, count, "--fs", lab.FS.FilesystemName)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("retention %s%s of %s: exit status %d: %s", count, period, directory, code, out)
	return code, string(out)
}

// created returns how many snapshots a schedule has added.
func created(t *testing.T, lab *harness.Lab, lease *snapschedule.Lease) int {
	t.Helper()
	status, err := lease.Status(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	return status.Created
}

// waitRuns waits until a schedule has added three snapshots more than before, which was
// counted after the command for the retention, and counts the snapshots that are left. The
// first run can have begun without the retention, and a run counts its snapshot before it
// deletes others. The second run has then ended, and it has read the retention.
func waitRuns(t *testing.T, lab *harness.Lab, lease *snapschedule.Lease, before int) snapshots {
	t.Helper()
	runs, err := harness.Poll(lab.Ctx, 5*time.Minute, time.Minute, 2*time.Second, func(ctx context.Context) (int, bool, error) {
		status, err := lease.Status(ctx)
		return status.Created - before, status.Created >= before+3, err
	})
	if err != nil {
		t.Fatalf("condition not established: %d new snapshots of %s: %v", runs.Value, lease.Path, err)
	}
	names := harness.Decode[[]string](t, lab.Python(listProgram, lab.FS.FilesystemName, lease.Path))
	t.Logf("%s: %q", lease.Path, names)
	var s snapshots
	for _, name := range names {
		switch {
		case name == "manual":
			s.Manual = true
		case strings.HasPrefix(name, "scheduled-2020-"):
			s.Old++
		}
	}
	return s
}
