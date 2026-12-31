package mds_requests_json

import (
	_ "embed"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// dumpRequestsProgram has two libcephfs clients in one process, one of which waits in two
// threads. It fails unless every lock is taken, refused and released as the steps say.
//
//go:embed dump_requests_of_waiting_locks.py
var dumpRequestsProgram string

// request is the inode and the transaction ID of a waiting lock request.
type request [2]uint64

// requests are the lock requests in one reply, sorted, by the way in which it was decoded.
type requests struct {
	EveryMember []request `json:"every_member"`
	AsUsual     []request `json:"as_usual"`
}

func dumpRequestsOfWaitingLocks(lab *harness.Lab) requests {
	lab.T.Helper()
	var got requests
	raw, err := lab.RunPythonLimited(lab.Ctx, harness.PythonLimits{Timeout: 2 * time.Minute}, &got, dumpRequestsProgram, lab.FS.FilesystemName)
	if err != nil {
		lab.T.Fatalf("the locks, the reply or the cleanup failed: %v", err)
	}
	lab.T.Logf("%s", raw)
	return got
}

// requireTwoRequests requires two requests for different files with different transaction
// IDs.
func requireTwoRequests(t *testing.T, r []request) {
	t.Helper()
	if len(r) != 2 || r[0][0] == 0 || r[1][0] == 0 || r[0][0] == r[1][0] || r[0][1] == 0 || r[1][1] == 0 || r[0][1] == r[1][1] {
		t.Fatalf("condition not established: the reply does not have two different requests: %v", r)
	}
}
