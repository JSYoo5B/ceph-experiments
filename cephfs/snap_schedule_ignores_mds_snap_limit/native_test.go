package snap_schedule_ignores_mds_snap_limit_test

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

//go:embed snapshots.py
var snapshotsProgram string

const option, limit = "mds_max_snaps_per_dir", "200"

// TestSnapshotLimit reports whether the retention of scheduled snapshots ignores a limit
// that is only set for the MDS.
func TestSnapshotLimit(t *testing.T) {
	// Given a schedule whose retention of 150 snapshots keeps 130 old ones, because the
	// limit of 200 is set for all daemons.
	lab := harness.Start(t)
	enableSchedules(t, lab)
	lab.Exec("ceph", "config", "set", "global", option, limit)
	o := observation{Global: retain(t, lab, "/global")}

	// When another directory gets the same, and the limit is only set for the MDS.
	lab.Exec("ceph", "config", "set", "mds", option, limit)
	lab.Exec("ceph", "config", "rm", "global", option)
	o.MDS = retain(t, lab, "/mds")

	// Then an affected version has deleted old snapshots, and a fixed one none.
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

// retain creates a directory with old snapshots, gives it a schedule and returns its
// snapshots after the second new one.
func retain(t *testing.T, lab *harness.Lab, directory string) snapshots {
	t.Helper()
	status, err := lab.FS.MDSStatus(lab.Ctx)
	if err != nil || len(status.Active) != 1 {
		t.Fatalf("want one active MDS: %+v, %v", status, err)
	}
	value, err := harness.Poll(lab.Ctx, time.Minute, 30*time.Second, time.Second, func(context.Context) (string, bool, error) {
		value := harness.Decode[map[string]string](t, lab.Exec("ceph", "tell", "mds."+status.Active[0].Name, "config", "get", option))[option]
		return value, value == limit, nil
	})
	if err != nil {
		t.Fatalf("condition not established: the limit of the MDS is %q: %v", value.Value, err)
	}
	lab.Python(snapshotsProgram, lab.FS.FilesystemName, directory, fmt.Sprint(old))

	schedule, err := snapschedule.Add(lab.Ctx, lab.FS, snapschedule.Config{Path: directory, Repeat: "1m", Retention: map[string]int{"n": 150}})
	if err != nil {
		t.Fatal(err)
	}
	created, err := harness.Poll(lab.Ctx, 5*time.Minute, time.Minute, 2*time.Second, func(ctx context.Context) (int, bool, error) {
		status, err := schedule.Status(ctx)
		return status.Created, status.Created >= 2, err
	})
	if err != nil {
		t.Fatalf("condition not established: %d new snapshots of %s: %v", created.Value, directory, err)
	}
	// The snapshots stay without the schedule.
	if err := schedule.Restore(lab.Ctx); err != nil {
		t.Fatal(err)
	}
	names, err := schedule.Snapshots(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	var s snapshots
	for _, name := range names {
		if strings.HasPrefix(name, "scheduled-2020-") {
			s.Old++
		} else {
			s.New++
		}
	}
	t.Logf("%s: %+v", directory, s)
	return s
}
