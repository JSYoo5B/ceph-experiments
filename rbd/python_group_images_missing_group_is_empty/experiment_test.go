package python_group_images_missing_group_is_empty

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestMissingGroup lists the images of a group that does not exist.
func TestMissingGroup(t *testing.T) {
	// Given a pool with one group without images, for which the list is empty.
	lab := harness.Start(t)
	lab.Exec("rbd", "group", "create", pool+"/tc-group")
	requireEmptyGroup(lab, "tc-group")

	// When the Python binding and rbd list the images of another group, which does not exist.
	got := listInPython(lab, "tc-missing")
	exit, _ := listWithRBD(lab, "tc-missing")

	// Then the binding raises the exception for a missing object. The defect is reproduced if
	// it returns an empty list. rbd succeeds on every version, because it hides this error
	// itself.
	switch {
	case got == "0 images" && exit == 0:
		lab.Reproduced("a missing group has an empty list of images")
	case got == "missing" && exit == 0:
		lab.NotReproduced()
	default:
		t.Fatalf("a missing group: %q in Python, exit code %d of rbd", got, exit)
	}
}
