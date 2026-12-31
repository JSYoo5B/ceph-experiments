package unknown_retention_period_prunes_all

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

// old is the number of old scheduled snapshots of each directory.
const old = 5

// The filesystem is not mounted in the container, so all access to it needs libcephfs.
var (
	//go:embed create_scheduled_snapshots.py
	createSnapshotsProgram string
	//go:embed list_snapshots.py
	listSnapshotsProgram string
)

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

// createSnapshots creates a directory with old scheduled snapshots and the snapshot
// "manual".
func createSnapshots(lab *harness.Lab, directory string, count int) {
	lab.T.Helper()
	lab.Python(createSnapshotsProgram, lab.FS.FilesystemName, directory, fmt.Sprint(count))
}

func addSchedule(lab *harness.Lab, directory, repeat string) *snapschedule.Lease {
	lab.T.Helper()
	schedule, err := snapschedule.Add(lab.Ctx, lab.FS, snapschedule.Config{Path: directory, Repeat: repeat})
	if err != nil {
		lab.T.Fatal(err)
	}
	return schedule
}

// answer is what the module did with a retention.
type answer string

const (
	accepted answer = "accepted"
	refused  answer = "refused as invalid"
	failed   answer = "failed for another reason"
)

func addRetention(lab *harness.Lab, directory, period, count string) answer {
	lab.T.Helper()
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Client, "ceph", "fs", "snap-schedule", "retention", "add", directory, period, count, "--fs", lab.FS.FilesystemName)
	if err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("retention %s%s of %s: exit status %d: %s", count, period, directory, code, out)
	return newAnswer(count+period, code, string(out))
}

// newAnswer reads the answer to a retention. The exit status is the same for a missing
// schedule, so only the message tells that the module refused the period.
func newAnswer(retention string, code int, output string) answer {
	switch {
	case code == 0:
		return accepted
	case strings.Contains(output, "Retention spec "+retention+" is invalid"):
		return refused
	}
	return failed
}

func requireAccepted(t *testing.T, a answer) {
	t.Helper()
	if a != accepted {
		t.Fatalf("control not established: the retention with a known period: %s", a)
	}
}

// countCreated returns how many snapshots a schedule has taken.
func countCreated(lab *harness.Lab, schedule *snapschedule.Lease) int {
	lab.T.Helper()
	status, err := schedule.Status(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	return status.Created
}

// waitCreated waits until a schedule has taken this many snapshots. The first run after a
// new retention can have begun without it, and a run counts its snapshot before it deletes
// others. After three more snapshots the second run has ended, and it has read the
// retention.
func waitCreated(lab *harness.Lab, schedule *snapschedule.Lease, count int) {
	lab.T.Helper()
	created, err := harness.Poll(lab.Ctx, 5*time.Minute, time.Minute, 2*time.Second, func(ctx context.Context) (int, bool, error) {
		status, err := schedule.Status(ctx)
		return status.Created, status.Created >= count, err
	})
	if err != nil {
		lab.T.Fatalf("condition not established: %s has %d new snapshots, want %d: %v", schedule.Path, created.Value, count, err)
	}
}

// snapshots counts the old scheduled snapshots that are left, and reports whether "manual"
// is.
type snapshots struct {
	Old    int
	Manual bool
}

var (
	allLeft        = snapshots{Old: old, Manual: true}
	onlyManualLeft = snapshots{Old: 0, Manual: true}
)

func listSnapshots(lab *harness.Lab, directory string) snapshots {
	lab.T.Helper()
	names := harness.Decode[[]string](lab.T, lab.Python(listSnapshotsProgram, lab.FS.FilesystemName, directory))
	lab.T.Logf("%s: %q", directory, names)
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

func requireAllLeft(t *testing.T, s snapshots) {
	t.Helper()
	if s != allLeft {
		t.Fatalf("control not established: the snapshots with a known period: %+v", s)
	}
}
