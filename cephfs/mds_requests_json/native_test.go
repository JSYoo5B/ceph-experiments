package mds_requests_json_test

import (
	_ "embed"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// waitingLocks holds the locks of two files with one client, lets another one
// wait for both and prints what mds_requests of the waiting client says.
//
//go:embed waiting_locks.py
var waitingLocks string

// TestCephFSConcurrentMDSRequestsJSON reports whether the mds_requests reply of
// a client with two pending requests loses one of them in an ordinary JSON
// decoder.
func TestCephFSConcurrentMDSRequestsJSON(t *testing.T) {
	// Given a filesystem for two clients.
	lab := harness.Start(t)

	// When one client holds the locks of two files, the other one waits for
	// both, and the admin socket of the waiting client dumps mds_requests.
	observed := dumpWhileTwoLocksWait(t, lab)

	// Then an affected client gives both requests the same JSON key, so that
	// an ordinary decoder keeps one, and a fixed one lists both.
	lab.Report(judge(observed))
}

// dumpWhileTwoLocksWait returns the requests in one reply that was read while
// both locks were waited for. The program fails unless each lock was contended
// before, each waiter finished with the release of its own lock, and no lock
// request was pending before and after.
func dumpWhileTwoLocksWait(t *testing.T, lab *harness.Lab) observation {
	t.Helper()
	var observed observation
	raw, err := lab.RunPythonLimited(lab.Ctx, harness.PythonLimits{Timeout: 2 * time.Minute}, &observed, waitingLocks, lab.FS.FilesystemName)
	if err != nil {
		t.Fatalf("file lock controls, observation or cleanup failed: %v", err)
	}
	t.Logf("observed: %s", raw)
	return observed
}
