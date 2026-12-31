package rank0_damaged_after_interrupted_stop

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/cephfs"
)

// killPoint is the assertion with which the value 10 of mds_kill_shutdown_at ends the MDS.
const killPoint = "FAILED ceph_assert(kill_shutdown_at != KILL_SHUTDOWN_AT::SHUTDOWN_EMPTYSUBTREES)"

// addStandby adds an MDS next to the active one.
func addStandby(lab *harness.Lab) {
	lab.T.Helper()
	if err := lab.FS.ScaleMDS(lab.Ctx, 1, 1); err != nil {
		lab.T.Fatal(err)
	}
}

// findDaemons returns the only active MDS and the only standby.
func findDaemons(lab *harness.Lab) (active, standby *cephfs.MDS) {
	lab.T.Helper()
	status, err := lab.FS.MDSStatus(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	if len(status.Active) != 1 || len(status.Standby) != 1 {
		lab.T.Fatalf("condition not established: the MDS daemons: %+v", status)
	}
	find := func(name string) *cephfs.MDS {
		lab.T.Helper()
		daemons := lab.FS.MDSs()
		i := slices.IndexFunc(daemons, func(d *cephfs.MDS) bool { return d.DaemonName == name })
		if i < 0 {
			lab.T.Fatalf("no container of the MDS %s", name)
		}
		return daemons[i]
	}
	return find(status.Active[0].Name), find(status.Standby[0].Name)
}

// mdsMap has the ranks of the filesystem by state.
type mdsMap struct {
	In, Failed, Damaged []int
}

// stopped reports whether no rank is left.
func (m mdsMap) stopped() bool {
	return len(m.In)+len(m.Failed)+len(m.Damaged) == 0
}

// waitStop waits up to four minutes until the filesystem has no rank any more or a damaged
// one, and returns the last ranks in any case.
func waitStop(lab *harness.Lab) mdsMap {
	lab.T.Helper()
	last, err := harness.Poll(lab.Ctx, 4*time.Minute, 30*time.Second, time.Second, func(context.Context) (mdsMap, bool, error) {
		m := harness.Decode[struct {
			MDSMap mdsMap `json:"mdsmap"`
		}](lab.T, lab.Exec("ceph", "fs", "get", lab.FS.FilesystemName, "--format", "json")).MDSMap
		return m, m.stopped() || len(m.Damaged) > 0, nil
	})
	lab.T.Logf("the filesystem after down: %+v, %v", last.Value, err)
	return last.Value
}

func requireStopped(t *testing.T, m mdsMap) {
	t.Helper()
	if !m.stopped() {
		t.Fatalf("control not established: the filesystem after down: %+v", m)
	}
}

// waitActive waits until the filesystem has its active MDS again.
func waitActive(lab *harness.Lab) {
	lab.T.Helper()
	last, err := harness.Poll(lab.Ctx, 2*time.Minute, 30*time.Second, time.Second, func(ctx context.Context) (int, bool, error) {
		status, err := lab.FS.MDSStatus(ctx)
		if err != nil {
			return 0, false, err
		}
		return len(status.Active), len(status.Active) == 1 && status.Active[0].State == "up:active", nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: %d active MDS daemons after up: %v", last.Value, err)
	}
}

// waitOption waits until the MDS itself has the value of an option.
func waitOption(lab *harness.Lab, mds *cephfs.MDS, option, value string) {
	lab.T.Helper()
	last, err := harness.Poll(lab.Ctx, time.Minute, 30*time.Second, time.Second, func(context.Context) (string, bool, error) {
		got := harness.Decode[map[string]string](lab.T, lab.Exec("ceph", "tell", "mds."+mds.DaemonName, "config", "get", option))[option]
		return got, got == value, nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the MDS has %s=%q, want %q: %v", option, last.Value, value, err)
	}
}

// waitKilled waits until the container of the MDS has stopped, and requires that the option
// has ended the MDS.
func waitKilled(lab *harness.Lab, mds *cephfs.MDS) {
	lab.T.Helper()
	if _, err := harness.Poll(lab.Ctx, 3*time.Minute, 30*time.Second, time.Second, func(ctx context.Context) (bool, bool, error) {
		state, err := mds.State(ctx)
		if err != nil {
			return false, false, err
		}
		return state.Running, !state.Running, nil
	}); err != nil {
		lab.T.Fatalf("condition not established: the MDS still runs: %v", err)
	}
	if !strings.Contains(readLog(lab, mds), killPoint) {
		lab.T.Fatalf("condition not established: the MDS %s did not end at the kill point", mds.DaemonName)
	}
}

func readLog(lab *harness.Lab, mds *cephfs.MDS) string {
	lab.T.Helper()
	logs, err := mds.Logs(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	log, err := io.ReadAll(logs)
	if err := errors.Join(err, logs.Close()); err != nil {
		lab.T.Fatal(err)
	}
	return string(log)
}
