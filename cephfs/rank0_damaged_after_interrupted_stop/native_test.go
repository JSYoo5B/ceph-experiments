package rank0_damaged_after_interrupted_stop_test

import (
	"context"
	_ "embed"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/cephfs"
)

//go:embed files.py
var filesProgram string

// TestInterruptedStop reports whether rank 0 is damaged after its MDS died at the end of a
// stop of the filesystem.
func TestInterruptedStop(t *testing.T) {
	// Given a filesystem with files and a standby, which can go down and up again.
	lab := harness.Start(t)
	name := lab.FS.FilesystemName
	if err := lab.FS.ScaleMDS(lab.Ctx, 1, 1); err != nil {
		t.Fatal(err)
	}
	lab.Python(filesProgram, name, "write")
	lab.Exec("ceph", "fs", "set", name, "down", "true")
	if m := waitStop(t, lab); !m.stopped() {
		t.Fatalf("control not established: the filesystem after down: %+v", m)
	}
	bringUp(t, lab)

	// When the active MDS dies after the last event in its journal.
	status, err := lab.FS.MDSStatus(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(status.Active) != 1 || len(status.Standby) != 1 {
		t.Fatalf("condition not established: the MDS daemons: %+v", status)
	}
	victim := status.Active[0].Name
	lab.Exec("ceph", "config", "set", "mds."+victim, "mds_kill_shutdown_at", "10")
	waitOption(t, lab, victim)
	lab.Exec("ceph", "fs", "set", name, "down", "true")
	waitDeath(t, lab, daemon(t, lab, victim))
	m := waitStop(t, lab)

	// Then the rank of an affected version is damaged. The standby of a fixed one ends the
	// stop, and the files are still there.
	symptoms, err := judge(m, readLog(t, lab, daemon(t, lab, status.Standby[0].Name)))
	if err == nil && len(symptoms) == 0 {
		bringUp(t, lab)
	}
	lab.Report(symptoms, err)
}

// waitStop waits until the filesystem has no rank any more or a damaged one.
func waitStop(t *testing.T, lab *harness.Lab) mdsMap {
	t.Helper()
	last, err := harness.Poll(lab.Ctx, 4*time.Minute, 30*time.Second, time.Second, func(context.Context) (mdsMap, bool, error) {
		m := readMap(t, lab)
		return m, m.stopped() || len(m.Damaged) > 0, nil
	})
	t.Logf("the filesystem after down: %+v, %v", last.Value, err)
	return last.Value
}

func readMap(t *testing.T, lab *harness.Lab) mdsMap {
	t.Helper()
	return harness.Decode[struct {
		MDSMap mdsMap `json:"mdsmap"`
	}](t, lab.Exec("ceph", "fs", "get", lab.FS.FilesystemName, "--format", "json")).MDSMap
}

// bringUp sets the filesystem up again and reads its files.
func bringUp(t *testing.T, lab *harness.Lab) {
	t.Helper()
	lab.Exec("ceph", "fs", "set", lab.FS.FilesystemName, "down", "false")
	last, err := harness.Poll(lab.Ctx, 2*time.Minute, 30*time.Second, time.Second, func(ctx context.Context) (int, bool, error) {
		status, err := lab.FS.MDSStatus(ctx)
		if err != nil {
			return 0, false, err
		}
		return len(status.Active), len(status.Active) == 1 && status.Active[0].State == "up:active", nil
	})
	if err != nil {
		t.Fatalf("condition not established: %d active MDS daemons after up: %v", last.Value, err)
	}
	lab.Python(filesProgram, lab.FS.FilesystemName, "read")
}

// waitOption waits until the MDS has the option that ends it.
func waitOption(t *testing.T, lab *harness.Lab, mds string) {
	t.Helper()
	if _, err := harness.Poll(lab.Ctx, time.Minute, 30*time.Second, time.Second, func(context.Context) (string, bool, error) {
		got := harness.Decode[map[string]string](t, lab.Exec("ceph", "tell", "mds."+mds, "config", "get", "mds_kill_shutdown_at"))["mds_kill_shutdown_at"]
		return got, got == "10", nil
	}); err != nil {
		t.Fatalf("condition not established: the option of the MDS: %v", err)
	}
}

func daemon(t *testing.T, lab *harness.Lab, name string) *cephfs.MDS {
	t.Helper()
	daemons := lab.FS.MDSs()
	i := slices.IndexFunc(daemons, func(d *cephfs.MDS) bool { return d.DaemonName == name })
	if i < 0 {
		t.Fatalf("no container of the MDS %s", name)
	}
	return daemons[i]
}

// waitDeath waits until the container of an MDS has stopped, and requires that the option
// has ended the MDS.
func waitDeath(t *testing.T, lab *harness.Lab, mds *cephfs.MDS) {
	t.Helper()
	if _, err := harness.Poll(lab.Ctx, 3*time.Minute, 30*time.Second, time.Second, func(ctx context.Context) (bool, bool, error) {
		state, err := mds.State(ctx)
		if err != nil {
			return false, false, err
		}
		return state.Running, !state.Running, nil
	}); err != nil {
		t.Fatalf("condition not established: the MDS still runs: %v", err)
	}
	if !strings.Contains(readLog(t, lab, mds), killPoint) {
		t.Fatalf("condition not established: the MDS %s did not end at the kill point", mds.DaemonName)
	}
}

func readLog(t *testing.T, lab *harness.Lab, mds *cephfs.MDS) string {
	t.Helper()
	logs, err := mds.Logs(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	log, err := io.ReadAll(logs)
	if err := errors.Join(err, logs.Close()); err != nil {
		t.Fatal(err)
	}
	return string(log)
}
