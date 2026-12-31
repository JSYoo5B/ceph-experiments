package encrypted_fast_diff_offsets

import (
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const mib = 1 << 20

type diffCase struct {
	encrypted bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestFastDiff asks which objects of an image have data.
func TestFastDiff(t *testing.T) {
	// The cases share the cluster: each has an image of its own.
	lab := harness.Start(t)
	for name, c := range map[string]diffCase{
		"a plain image": {
			encrypted:            false,
			reproducesOnAffected: false,
		},
		"an encrypted image": {
			encrypted:            true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testFastDiff(lab.In(t), c) })
	}
}

func testFastDiff(lab *harness.Lab, c diffCase) {
	// Given an image of 64 MiB with objects of 4 MiB and the feature fast-diff.
	image := imageOfCase(lab)
	lab.Exec("rbd", "create", image, "--size", "64M", "--object-size", "4M", "--image-feature", "layering,exclusive-lock,object-map,fast-diff")
	if c.encrypted {
		formatLUKS1(lab, image)
	}

	// When one program opens the image, with its encryption loaded, and does this:
	//  1. It writes 4 KiB at 0 and at 20 MiB.
	//  2. It calls diff_iterate without whole_object, which returns the written parts.
	//  3. It calls diff_iterate with whole_object, which returns the objects.
	got := writeAndDiff(lab, image, c.encrypted, 0, 20*mib)
	requireFastDiff(lab.T, got)
	requireExtents(lab.T, got.Parts, extent{0, 4096}, extent{20 * mib, 4096})

	// Then the diff returns the objects with these offsets. The defect is reproduced if it
	// returns the object with the header, and the others behind their place by the size of the
	// header.
	want := []extent{{0, 4 * mib}, {20 * mib, 4 * mib}}
	if !c.reproducesOnAffected {
		requireExtents(lab.T, got.Objects, want...)
		return
	}
	header := 64*mib - got.Size
	requireWholeObjects(lab.T, header)
	switch {
	case slices.Equal(got.Objects, []extent{{0, 4 * mib}, {header, 4 * mib}, {20*mib + header, 4 * mib}}):
		lab.Reproduced("a fast diff of an encrypted image reports shifted offsets")
	case slices.Equal(got.Objects, want):
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the encrypted image has the objects %v", got.Objects)
	}
}
