package reclaim_closing_open_test

import (
	"bufio"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/cephfs"
)

// closingHold is how long, in seconds, the overlap flow's mount is given
// while the OSD writes are still paused. It is shorter than the mount's
// client_mount_timeout of 30 seconds.
const closingHold = 15

// reclaimProgram runs the control flow and the overlap flow and prints a
// closingReport.
//
//go:embed reclaim.py
var reclaimProgram string

// TestCephFSReclaimOpenOnClosingSession reports whether the MDS refuses a
// client's session open that reaches the client's own session while that
// session is still closing, as a duplicated session uuid.
func TestCephFSReclaimOpenOnClosingSession(t *testing.T) {
	// Given a filesystem with one MDS that logs what happens to its sessions.
	lab := harness.Start(t)
	logSessions(t, lab)

	// When a client takes over the UUID of another one, which closes its first
	// session, and mounts while paused OSDs keep the MDS from finishing that
	// close. The control does the same without the pause.
	report := reclaimWithAndWithoutPause(t, lab)
	mdsLog := requireMDSLog(t, lab, report.Control.Reclaimer, report.Overlap.Reclaimer)

	// Then an affected MDS refuses the mount with EPERM as a duplicate of the
	// client's own session, and a fixed one lets it wait for the close and
	// succeed.
	lab.Report(judgeReclaim(report, mdsLog))
}

// logSessions makes the only MDS log its session requests and events.
func logSessions(t *testing.T, lab *harness.Lab) {
	t.Helper()
	if n := len(lab.FS.MDSs()); n != 1 {
		t.Fatalf("condition not established: the filesystem has %d MDS daemons, want one", n)
	}
	lab.Exec("ceph", "config", "set", "mds", "debug_mds", "10")
}

// reclaimWithAndWithoutPause runs both flows. The pause flags of the OSDs are
// cleared before the cluster goes away, also after a failure.
func reclaimWithAndWithoutPause(t *testing.T, lab *harness.Lab) closingReport {
	t.Helper()
	t.Cleanup(func() {
		ctx, stop := context.WithTimeout(context.Background(), time.Minute)
		defer stop()
		if out, err := lab.Cluster.Ceph(ctx, "osd", "unpause"); err != nil {
			t.Errorf("clear the OSD pause flags: %v: %s", err, out)
		}
	})
	var report closingReport
	raw, err := lab.RunPythonLimited(lab.Ctx, harness.PythonLimits{Timeout: 8 * time.Minute, MaxStdout: 1 << 20, MaxStderr: 64 << 10}, &report,
		reclaimProgram, lab.FS.FilesystemName, closingControlUUID, closingOverlapUUID, fmt.Sprint(closingShutdownTimeout), fmt.Sprint(closingHold))
	if err != nil {
		t.Fatalf("the actor: %v stdout=%.2048s", err, raw)
	}
	t.Logf("actor: %s", raw)
	return report
}

// closingSessionLine selects the session lines of the MDS log.
var closingSessionLine = regexp.MustCompile(`client_session\(|_session_logged|journal_close_session|(add|remove)_session|duplicated session uuid|existing session|ESession`)

// requireMDSLog returns the lines of closingMDSLog from the only MDS.
func requireMDSLog(t *testing.T, lab *harness.Lab, clients ...uint64) []string {
	t.Helper()
	lines, err := closingMDSLog(lab.FS.MDSs()[0], clients...)
	if err != nil {
		t.Fatalf("the MDS log: %v", err)
	}
	for _, line := range lines {
		t.Logf("mds: %s", line)
	}
	return lines
}

// closingMDSLog reads the MDS container's log to its end and returns, in
// their order, the session lines (session requests, journaled session
// events, session map changes and duplicated-UUID refusals) that name one of
// the reclaimers' client entities.
// A log that cannot be opened or read to its end is an error, whatever was
// read of it.
func closingMDSLog(mds *cephfs.MDS, clients ...uint64) (found []string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	logs, err := mds.Logs(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, logs.Close()) }()
	var entities []*regexp.Regexp
	for _, id := range clients {
		entities = append(entities, regexp.MustCompile(fmt.Sprintf(`client\.%d\b`, id)))
	}
	scanner := bufio.NewScanner(logs)
	scanner.Buffer(make([]byte, 64<<10), 4<<20)
	for scanner.Scan() {
		line := scanner.Text()
		if !closingSessionLine.MatchString(line) {
			continue
		}
		for _, entity := range entities {
			if entity.MatchString(line) {
				found = append(found, line)
				break
			}
		}
	}
	return found, scanner.Err()
}
