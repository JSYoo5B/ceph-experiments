package free_score_reports_missing_wal_device

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type storeCase struct {
	mkfsOptions []string
	// has and lacks are the devices of the store, with the names of the tool.
	has, lacks []string
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestFreeScore asks for the free space of all devices of a store.
func TestFreeScore(t *testing.T) {
	// The cases share the cluster: each has a store in files of its own, and none uses the
	// OSD of the cluster.
	lab := harness.Start(t)
	for name, c := range map[string]storeCase{
		"a data, a DB and a WAL device": {
			mkfsOptions:          []string{"--bluestore-block-db-create=true", "--bluestore-block-wal-create=true"},
			has:                  []string{"block", "bluefs-db", "bluefs-wal"},
			reproducesOnAffected: false,
		},
		"a data device": {
			has: []string{"block"}, lacks: []string{"bluefs-db", "bluefs-wal"},
			reproducesOnAffected: true,
		},
		"a data and a DB device": {
			mkfsOptions: []string{"--bluestore-block-db-create=true"},
			has:         []string{"block", "bluefs-db"}, lacks: []string{"bluefs-wal"},
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testFreeScore(lab.In(t), c) })
	}
}

func testFreeScore(lab *harness.Lab, c storeCase) {
	// Given the store of an OSD that has these devices and does not run.
	path := makeStore(lab, c.mkfsOptions...)

	// When the tool prints how fragmented the free space is, and the free space itself,
	// without a choice of the device.
	score := runTool(lab, "free-score", path)
	dump := runTool(lab, "free-dump", path)

	// Then it answers for the devices of the store. The defect is reproduced if it also
	// prints a failure for each device that the store does not have.
	if !c.reproducesOnAffected {
		requireAnswers(lab.T, score, c.has)
		requireAnswers(lab.T, dump, c.has)
		return
	}
	switch {
	case score.has(c.has, c.lacks) && dump.has(c.has, c.lacks):
		lab.Reproduced("free-score and free-dump report a failure for devices that the store does not have")
	case score.has(c.has, nil) && dump.has(c.has, nil):
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the tool neither only answers for %q nor also fails for %q: free-score %+v, free-dump %+v", c.has, c.lacks, score, dump)
	}
}
