package mds_requests_json

import (
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestRequestsOfTwoWaitingLocks reads the requests that a client has sent to the MDS while
// it waits for the locks of two files.
func TestRequestsOfTwoWaitingLocks(t *testing.T) {
	// Given a filesystem.
	lab := harness.Start(t)

	// When "mds_requests" is read from the admin socket of a client that waits for two
	// locks. One Python program does all of this, because the locks and the socket end with
	// the process of the clients:
	//  1. A holder and a waiter mount the filesystem. The waiter has no lock request.
	//  2. The holder takes an exclusive lock on each of two files. The waiter cannot take
	//     them without waiting.
	//  3. The waiter asks for both locks at once and has to wait.
	//  4. "ceph --admin-daemon <socket of the waiter> mds_requests" is read. The reply is
	//     decoded once with every member of an object and once as usual, where a later
	//     member replaces an earlier one with the same key.
	//  5. The holder releases one lock after the other, and each time the waiter gets
	//     exactly this one. No lock request is left.
	got := dumpRequestsOfWaitingLocks(lab)
	requireTwoRequests(t, got.EveryMember)

	// Then a usual decoder finds both requests. The defect is reproduced if it finds only
	// one of them, because both have the same key.
	switch {
	case len(got.AsUsual) == 1 && slices.Contains(got.EveryMember, got.AsUsual[0]):
		lab.Reproduced("an ordinary JSON decoder loses one of the two waiting requests")
	case slices.Equal(got.AsUsual, got.EveryMember):
		lab.NotReproduced()
	default:
		t.Fatalf("a usual decoder finds neither both requests nor one of them: %v, want %v", got.AsUsual, got.EveryMember)
	}
}
