package regrown_range_missing_in_fast_diff

import (
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type resizeCase struct {
	image string
	// snapshot creates a snapshot while the image is small.
	snapshot bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestResize shrinks an image, grows it again and lists the change that this makes.
func TestResize(t *testing.T) {
	// The cases share the cluster: each has images of its own.
	lab := harness.Start(t)
	lab.Exec("ceph", "osd", "pool", "create", pool, "8")
	lab.Exec("rbd", "pool", "init", pool)
	for name, c := range map[string]resizeCase{
		"without a snapshot of the small image": {
			image: "tc-plain", snapshot: false,
			reproducesOnAffected: false,
		},
		"with a snapshot of the small image": {
			image: "tc-snapshot", snapshot: true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testResize(lab.In(t), c) })
	}
}

func testResize(lab *harness.Lab, c resizeCase) {
	// Given an image with two objects of data, a snapshot, and two copies with this snapshot.
	image := pool + "/" + c.image
	fast, exact := image+"-fast", image+"-exact"
	createImage(lab, image, "8M")
	fill(lab, c.image, "A", 2*objectSize)
	lab.Exec("rbd", "snap", "create", image+"@full")
	for _, copied := range []string{fast, exact} {
		createImage(lab, copied, "8M")
		copyChanges(lab, image+"@full", "", copied, false)
		if !sameContent(lab, image, copied) {
			lab.T.Fatalf("condition not established: %s differs from %s", copied, image)
		}
	}

	// When the image shrinks to one object and grows again, and the changes since the snapshot
	// go to the copies.
	lab.Exec("rbd", "resize", "--no-progress", image, "--size", "4M", "--allow-shrink")
	if c.snapshot {
		lab.Exec("rbd", "snap", "create", image+"@small")
	}
	lab.Exec("rbd", "resize", "--no-progress", image, "--size", "8M")
	requireFastDiff(lab, image)
	copyChanges(lab, image, "full", fast, true)
	copyChanges(lab, image, "full", exact, false)

	// Then the second object is a hole. A diff that asks the OSDs lists it, and the copy from
	// it is right. The defect is reproduced if a fast diff does not list it, and the copy from
	// it still has the old data.
	if got := diff(lab, image, "full", false); !slices.Equal(got, []extent{cut}) || !sameContent(lab, image, exact) {
		lab.T.Fatalf("control not established: the diff from the OSDs has %+v, or its copy differs", got)
	}
	got, same := diff(lab, image, "full", true), sameContent(lab, image, fast)
	switch {
	case slices.Equal(got, []extent{cut}) && same:
		if c.reproducesOnAffected {
			lab.NotReproduced()
		}
	case len(got) == 0 && !same && c.reproducesOnAffected:
		lab.Reproduced("a fast diff does not list the range that was cut off, and the copy keeps its data")
	default:
		lab.T.Fatalf("the fast diff has %+v, and the copy from it has the same content: %t", got, same)
	}
}
