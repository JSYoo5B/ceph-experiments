package ec_sparse_read_past_end

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type readCase struct {
	image string
	// dataPool has the data of the image if it is not the pool of the image.
	dataPool string
	// offset is where the read of 64 KiB begins. The image has 4 KiB of data at its start.
	offset int
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestSparseRead reads from an object of an RBD image that is shorter than the image needs.
func TestSparseRead(t *testing.T) {
	// The cases share the cluster: each has an image of its own, and none changes the
	// cluster.
	lab := harness.Start(t)
	createErasureCodedPool(lab, "erasure")
	for name, c := range map[string]readCase{
		"behind the data on the replicated pool": {
			image: "replicated", dataPool: "", offset: 1 << 20,
			reproducesOnAffected: false,
		},
		"the data on the erasure coded pool": {
			image: "erasure-start", dataPool: "erasure", offset: 0,
			reproducesOnAffected: false,
		},
		"behind the data on the erasure coded pool": {
			image: "erasure-behind", dataPool: "erasure", offset: 1 << 20,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testRead(lab.In(t), c) })
	}
}

func testRead(lab *harness.Lab, c readCase) {
	// Given an image with 4 KiB of data at its start. Its first object has this size, but
	// stands for 4 MiB of the image.
	createImage(lab, c.image, c.dataPool)
	writeStart(lab, c.image, 4096)

	// When a client reads 64 KiB of this object with a sparse read, which returns only the
	// parts that have data.
	got := readSparse(lab, c.image, c.offset, 64<<10)

	// Then the reply has a list of extents and the data. Each begins with its length in four
	// bytes, and an extent takes 16. The defect is reproduced if a reply without any data
	// ends after the list, because a client cannot decode it.
	want := content{Zeros: 64 << 10, Reply: 4 + 4}
	if c.offset == 0 {
		want = content{Data: 4096, Zeros: 60 << 10, Reply: 4 + 16 + 4 + 4096}
	}
	if !c.reproducesOnAffected {
		requireContent(lab.T, got, want)
		return
	}
	switch {
	case got == want:
		lab.NotReproduced()
	case got.Reply == 4:
		lab.Reproduced("the reply to a read behind the data of an object ends before the length of the data")
	default:
		lab.T.Fatalf("the reply is neither complete nor without the length of the data: %+v", got)
	}
}
