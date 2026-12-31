package rollback_missing_in_fast_diff

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type rollbackCase struct {
	image string
	// target is the snapshot of the rollback. Both have the same content, but only first is
	// the one that directly follows the write.
	target string
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestRollback rolls an image back and lists the change that this makes.
func TestRollback(t *testing.T) {
	// The cases share the cluster: each has an image of its own.
	lab := harness.Start(t)
	lab.Exec("ceph", "osd", "pool", "create", pool, "8")
	lab.Exec("rbd", "pool", "init", pool)
	for name, c := range map[string]rollbackCase{
		"to the snapshot after the write": {
			image: "tc-first", target: "first",
			reproducesOnAffected: false,
		},
		"to a snapshot without a change": {
			image: "tc-second", target: "second",
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testRollback(lab.In(t), c) })
	}
}

func testRollback(lab *harness.Lab, c rollbackCase) {
	// Given an image with two snapshots of the same data, and a third one after all data
	// changed.
	image := pool + "/" + c.image
	createImage(lab, image, "64M")
	fill(lab, c.image, "A", written)
	lab.Exec("rbd", "snap", "create", image+"@first")
	lab.Exec("rbd", "snap", "create", image+"@second")
	fill(lab, c.image, "B", written)
	lab.Exec("rbd", "snap", "create", image+"@changed")

	// When the image is rolled back to the old data and gets another snapshot.
	lab.Exec("rbd", "snap", "rollback", "--no-progress", image+"@"+c.target)
	lab.Exec("rbd", "snap", "create", image+"@rolled-back")

	// Then all data differs between the last two snapshots. A diff that asks the OSDs lists it.
	// The defect is reproduced if a fast diff lists nothing until the object map is rebuilt.
	requireFastDiff(lab, image+"@rolled-back")
	if got := size(diff(lab, image+"@rolled-back", "changed", false)); got != written {
		lab.T.Fatalf("control not established: the diff from the OSDs has %d bytes, want %d", got, written)
	}
	got := size(diff(lab, image+"@rolled-back", "changed", true))
	switch {
	case got == written:
		if c.reproducesOnAffected {
			lab.NotReproduced()
		}
	case got == 0 && c.reproducesOnAffected:
		lab.Exec("rbd", "object-map", "rebuild", "--no-progress", image+"@rolled-back")
		if got := size(diff(lab, image+"@rolled-back", "changed", true)); got != written {
			lab.T.Fatalf("control not established: the fast diff has %d bytes after the rebuild, want %d", got, written)
		}
		lab.Reproduced("a fast diff does not list the data that a rollback changed")
	default:
		lab.T.Fatalf("the fast diff has %d bytes, want %d", got, written)
	}
}
