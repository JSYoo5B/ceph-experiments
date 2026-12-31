package kill_only_session_during_create

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type evictCase struct {
	// clients have a session each. The session of the first one is evicted.
	clients int
	// create makes a create of the first client wait for the journal of the MDS.
	create bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestEvict evicts the session of a client.
func TestEvict(t *testing.T) {
	for name, c := range map[string]evictCase{
		"the only client is idle": {
			clients: 1, create: false,
			reproducesOnAffected: false,
		},
		"one of two clients creates a file": {
			clients: 2, create: true,
			reproducesOnAffected: false,
		},
		"the only client creates a file": {
			clients: 1, create: true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testEvict(t, c) })
	}
}

func testEvict(t *testing.T, c evictCase) {
	// Given a filesystem with one MDS.
	lab := harness.Start(t)

	// When the session of a client is evicted. One Python program does all of this, because
	// the clients end with their process:
	//  1. The clients mount the filesystem.
	//  2. With create, "ceph osd set pause" stops the journal of the MDS, and the first
	//     client creates a file. The create has to wait for the journal.
	//  3. "ceph tell mds.<filesystem>:0 session evict id=<ID of the first client>" is sent.
	//  4. With create, "ceph osd unset pause" follows as soon as the MDS has the session in
	//     the state "killing".
	//  5. The command gets its answer when the end of the session is in the journal, which
	//     is behind the create.
	got := evictFirstClient(lab, c.clients, c.create)
	requireSessions(t, got, c.clients)
	if c.create {
		requireKilledDuringCreate(t, got)
	}
	mds := readMDS(lab)

	// Then the session has ended, and the MDS still runs. The defect is reproduced if the
	// MDS aborts, because it counts no session when it answers the create.
	if !c.reproducesOnAffected {
		requireRunning(t, mds)
		requireEnded(t, got)
		return
	}
	switch {
	case mds == daemon{Crash: "sessions != 0"}:
		lab.Reproduced("the MDS aborts when it answers the create")
	case mds == daemon{Running: true} && got.Ended:
		lab.NotReproduced()
	default:
		t.Fatalf("the MDS neither aborted for the missing session nor ended it: %+v, %+v", mds, got)
	}
}
