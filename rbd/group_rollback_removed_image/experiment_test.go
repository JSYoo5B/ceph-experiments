package group_rollback_removed_image

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type rollbackCase struct {
	// removeImage removes one of the two images from the group after its snapshot.
	removeImage bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestGroupRollback rolls a group of images back to a snapshot.
func TestGroupRollback(t *testing.T) {
	// The cases share the cluster: each has a group and images of its own.
	lab := harness.Start(t)
	for name, c := range map[string]rollbackCase{
		"the group has all images of the snapshot": {
			removeImage:          false,
			reproducesOnAffected: false,
		},
		"an image has been removed from the group": {
			removeImage:          true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testRollback(lab.In(t), c) })
	}
}

func testRollback(lab *harness.Lab, c rollbackCase) {
	// Given a group with two images, a snapshot of the group, and other data in both images
	// after it.
	group := groupOfCase(lab)
	kept, other := group+"-kept", group+"-other"
	lab.Exec("rbd", "group", "create", group)
	for _, image := range []string{kept, other} {
		lab.Exec("rbd", "create", image, "--size", "4M", "--image-feature", "layering")
		lab.Exec("rbd", "group", "image", "add", group, image)
		write(lab, image, first)
	}
	lab.Exec("rbd", "group", "snap", "create", group+"@snapshot")
	write(lab, kept, second)
	write(lab, other, second)

	// When the group is rolled back, also after the removal of an image from it.
	if c.removeImage {
		lab.Exec("rbd", "group", "image", "remove", group, other)
	}
	requireContents(lab.T, readImages(lab, kept, other), contents{second, second})
	exit := rollBack(lab, group+"@snapshot")

	// Then the images of an unchanged group have their old data, and the rollback of the
	// smaller group is refused. The defect is reproduced if this rollback also overwrites the
	// removed image.
	got := readImages(lab, kept, other)
	if !c.reproducesOnAffected {
		requireSuccess(lab.T, exit)
		requireContents(lab.T, got, contents{first, first})
		return
	}
	switch {
	case exit == 0 && got == contents{first, first}:
		lab.Reproduced("the rollback of a group overwrites an image that was removed from the group")
	case exit == einval && got == contents{second, second}:
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the rollback has the exit code %d, and the images have %q", exit, got)
	}
}
