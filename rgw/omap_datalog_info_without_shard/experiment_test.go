package omap_datalog_info_without_shard

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type logCase struct {
	// objects is how many of the 128 shards have an object. The gateways create the object of
	// a shard with its first entry.
	objects int
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestStatus asks for the state of a data log of type omap.
func TestStatus(t *testing.T) {
	for name, c := range map[string]logCase{
		"all shards have an object": {objects: shards, reproducesOnAffected: false},
		"one shard has an object":   {objects: 1, reproducesOnAffected: true},
	} {
		t.Run(name, func(t *testing.T) { testStatus(t, c) })
	}
}

func testStatus(t *testing.T, c logCase) {
	// Given a data log of type omap without entries.
	lab := harness.Start(t)
	createLog(lab, c.objects)

	// When an administrator asks for its state.
	got := readStatus(lab)
	requireObjects(lab, c.objects)

	// Then the answer has all shards, each without an entry. The defect is reproduced if the
	// command fails, because it does not expect the empty reply for a missing object.
	switch got {
	case status{Shards: shards, Empty: true}:
		if c.reproducesOnAffected {
			lab.NotReproduced()
		}
	case status{ExitCode: got.ExitCode, EndOfBuffer: true}:
		if !c.reproducesOnAffected {
			t.Fatalf("control not established: %+v", got)
		}
		lab.Reproduced("the state of a data log of type omap fails while a shard has no object")
	default:
		t.Fatalf("the command neither answers nor fails at an empty reply: %+v", got)
	}
}
