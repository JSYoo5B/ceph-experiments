package snap_schedule_ignores_mds_snap_limit_test

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/cephfs/snapschedule"
)

//go:embed snapshots.py
var snapshotsProgram string

const (
	option, limit = "mds_max_snaps_per_dir", "200"
	// large is a retention between the default limit of 100 and the raised one.
	large = 150
)

// TestSnapshotLimit reports whether the retention of scheduled snapshots ignores a limit
// that is only set for the MDS.
func TestSnapshotLimit(t *testing.T) {
	// Given a manager that deletes the surplus of a small retention. A retention of 150
	// snapshots keeps 130 old ones, because the limit of 200 is set for all daemons.
	lab := harness.Start(t)
	enableSchedules(t, lab)
	lab.Exec("ceph", "config", "set", "global", option, limit)
	waitManager(t, lab, limit)
	o := observation{Few: retain(t, lab, "/few", few), Global: retain(t, lab, "/global", large)}

	// When another directory gets the same, and the limit is only set for the MDS.
	lab.Exec("ceph", "config", "set", "mds", option, limit)
	lab.Exec("ceph", "config", "rm", "global", option)
	waitManager(t, lab, "100")
	o.MDS = retain(t, lab, "/mds", large)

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

// waitManager waits until the active manager itself has a value for the limit.
func waitManager(t *testing.T, lab *harness.Lab, want string) {
	t.Helper()
	manager := harness.Decode[struct {
		Name string `json:"active_name"`
	}](t, lab.Exec("ceph", "mgr", "stat", "--format", "json")).Name
	waitLimit(t, lab, "mgr."+manager, want)
}

func waitLimit(t *testing.T, lab *harness.Lab, daemon, want string) {
	t.Helper()
	last, err := harness.Poll(lab.Ctx, time.Minute, 30*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		// The client can log to the standard error, which must not mix with the result.
		code, out, err := harness.ExecCombined(ctx, lab.Client, "sh", "-c", `exec ceph tell "$0" config get "$1" 2>/dev/null`, daemon, option)
		if err != nil {
			return err.Error(), false, nil
		}
		var value map[string]string
		if code != 0 || json.Unmarshal(out, &value) != nil {
			return string(out), false, nil
		}
		return value[option], value[option] == want, nil
	})
	if err != nil {
		t.Fatalf("condition not established: the limit of %s is %q, want %s: %v", daemon, last.Value, want, err)
	}
}

// retain creates a directory with old snapshots, gives it a schedule that keeps count of
// them, and returns its snapshots after the second new one.
func retain(t *testing.T, lab *harness.Lab, directory string, count int) snapshots {
	t.Helper()
	status, err := lab.FS.MDSStatus(lab.Ctx)
	if err != nil || len(status.Active) != 1 {
		t.Fatalf("want one active MDS: %+v, %v", status, err)
	}
	waitLimit(t, lab, "mds."+status.Active[0].Name, limit)
	lab.Python(snapshotsProgram, lab.FS.FilesystemName, directory, fmt.Sprint(old))

	schedule, err := snapschedule.Add(lab.Ctx, lab.FS, snapschedule.Config{Path: directory, Repeat: "1m", Retention: map[string]int{"n": count}})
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
