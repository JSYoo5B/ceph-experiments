package snap_schedule_ignores_mds_snap_limit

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

// old is the number of old scheduled snapshots of the directory. It is between the default
// limit and the raised one.
const old = 130

// createSnapshotsProgram needs libcephfs, because the filesystem is not mounted in the
// container.
//
//go:embed create_scheduled_snapshots.py
var createSnapshotsProgram string

// enableSchedules enables the module and waits until the manager has loaded it.
func enableSchedules(lab *harness.Lab) {
	lab.T.Helper()
	lab.Exec("ceph", "mgr", "module", "enable", "snap_schedule")
	out, err := harness.Poll(lab.Ctx, 3*time.Minute, time.Minute, time.Second, func(ctx context.Context) (string, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.Client, "ceph", "fs", "snap-schedule", "list", "/", "--fs", lab.FS.FilesystemName, "--format", "json")
		return string(out), code == 0, err
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the module snap_schedule: %v: %s", err, out.Value)
	}
	lab.Exec("ceph", "config", "set", "mgr", "mgr/snap_schedule/allow_m_granularity", "true")
}

func activeMDS(lab *harness.Lab) string {
	lab.T.Helper()
	status, err := lab.FS.MDSStatus(lab.Ctx)
	if err != nil || len(status.Active) != 1 {
		lab.T.Fatalf("want one active MDS: %+v, %v", status, err)
	}
	return "mds." + status.Active[0].Name
}

func activeManager(lab *harness.Lab) string {
	lab.T.Helper()
	return "mgr." + harness.Decode[struct {
		Name string `json:"active_name"`
	}](lab.T, lab.Exec("ceph", "mgr", "stat", "--format", "json")).Name
}

// waitLimit waits until the daemon itself has this limit of snapshots for a directory.
func waitLimit(lab *harness.Lab, daemon, want string) {
	lab.T.Helper()
	const option = "mds_max_snaps_per_dir"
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
		lab.T.Fatalf("condition not established: the limit of %s is %q, want %s: %v", daemon, last.Value, want, err)
	}
}

func createScheduledSnapshots(lab *harness.Lab, directory string, count int) {
	lab.T.Helper()
	lab.Python(createSnapshotsProgram, lab.FS.FilesystemName, directory, fmt.Sprint(count))
}

// snapshots counts the old snapshots that are left and those that the schedule added.
type snapshots struct{ Old, New int }

// keptBy reports whether these are the snapshots that a retention leaves of the old and the
// new ones. A new one can be there before the oldest one is deleted for it.
func (s snapshots) keptBy(retention int) bool {
	if old+s.New <= retention {
		return s.Old == old
	}
	total := s.Old + s.New
	return total == retention || total == retention+1
}

// runSchedule adds a schedule, waits until it has taken a number of snapshots, removes it
// and returns the snapshots of its directory.
func runSchedule(lab *harness.Lab, config snapschedule.Config, count int) snapshots {
	lab.T.Helper()
	schedule, err := snapschedule.Add(lab.Ctx, lab.FS, config)
	if err != nil {
		lab.T.Fatal(err)
	}
	created, err := harness.Poll(lab.Ctx, 5*time.Minute, time.Minute, 2*time.Second, func(ctx context.Context) (int, bool, error) {
		status, err := schedule.Status(ctx)
		return status.Created, status.Created >= count, err
	})
	if err != nil {
		lab.T.Fatalf("condition not established: %d new snapshots of %s: %v", created.Value, config.Path, err)
	}
	// The snapshots stay without the schedule.
	if err := schedule.Restore(lab.Ctx); err != nil {
		lab.T.Fatal(err)
	}
	names, err := schedule.Snapshots(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	var s snapshots
	for _, name := range names {
		if strings.HasPrefix(name, "scheduled-2020-") {
			s.Old++
		} else {
			s.New++
		}
	}
	lab.T.Logf("%+v: %+v", config, s)
	return s
}

func requireNew(t *testing.T, s snapshots, count int) {
	t.Helper()
	if s.New < count {
		t.Fatalf("condition not established: the schedule added %d snapshots, want %d", s.New, count)
	}
}

func requireKept(t *testing.T, s snapshots, retention int) {
	t.Helper()
	if !s.keptBy(retention) {
		t.Fatalf("control not established: a retention of %d snapshots with the limit for all daemons: %+v", retention, s)
	}
}
