package group_snap_default_quiesce

import (
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type quiesceCase struct {
	// target is what the snapshot is of: an image, or a group that has the image.
	target string
	// mode is the option rbd_default_snapshot_quiesce_mode of the client that creates the
	// snapshot.
	mode string
	// events are what a client that watches the image must see.
	events []string
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestSnapshotDefaultQuiesce creates a snapshot with the default quiesce mode of the client,
// while another client watches the image.
func TestSnapshotDefaultQuiesce(t *testing.T) {
	// The cases share the cluster: each has an image and a group of its own, and the mode is
	// an option of the client.
	lab := harness.Start(t)
	lab.Exec("rbd", "pool", "init", pool)
	for name, c := range map[string]quiesceCase{
		"image, required": {
			target: "image", mode: "required", events: []string{"quiesce", "unquiesce"},
			reproducesOnAffected: false,
		},
		"image, skip": {
			target: "image", mode: "skip", events: nil,
			reproducesOnAffected: false,
		},
		"group, required": {
			target: "group", mode: "required", events: []string{"quiesce", "unquiesce"},
			reproducesOnAffected: false,
		},
		"group, skip": {
			target: "group", mode: "skip", events: nil,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testSnapshot(lab.In(t), c) })
	}
}

func testSnapshot(lab *harness.Lab, c quiesceCase) {
	// Given a group with one image.
	group, image := namesOfCase(lab)
	lab.Exec("rbd", "group", "create", pool+"/"+group)
	lab.Exec("rbd", "create", pool+"/"+image, "--size", "1M")
	lab.Exec("rbd", "group", "image", "add", pool+"/"+group, pool+"/"+image)

	// When a snapshot is created without flags. One Python program has both clients, because
	// the callbacks of the first one run in its process:
	//  1. A client watches the image and acknowledges each request to quiesce.
	//  2. Another client with the default mode creates the snapshot.
	events := snapshotWatchedImage(lab, group, image, c.target, c.mode)
	requireSnapshot(lab, group, image, c.target)

	// Then the watching client is asked to quiesce only if the mode requires it. The defect is
	// reproduced if it is asked for a snapshot of the group although the mode is skip.
	if !c.reproducesOnAffected {
		requireEvents(lab.T, events, c.events)
		return
	}
	switch {
	case slices.Equal(events, []string{"quiesce", "unquiesce"}):
		lab.Reproduced("a group snapshot with the default mode skip quiesces the client of the image")
	case len(events) == 0:
		lab.NotReproduced()
	default:
		lab.T.Fatalf("unexpected callbacks: %q", events)
	}
}
