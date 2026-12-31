package multipart_part_storage_class

import (
	"bytes"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type classCase struct {
	bucket       string
	storageClass string
	// tailRules are the placement rules that the manifest can have for the parts.
	tailRules []string
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestReadPart reads the parts of an object by their number.
func TestReadPart(t *testing.T) {
	// The cases share the cluster: each has a bucket of its own, and none changes the
	// cluster.
	lab := harness.Start(t)
	for name, c := range map[string]classCase{
		"the parts are in the pool of the bucket": {
			bucket: "tc-mp-standard", storageClass: "STANDARD",
			tailRules:            []string{"default-placement", "default-placement/STANDARD"},
			reproducesOnAffected: false,
		},
		"the parts are in the pool of their storage class": {
			bucket: "tc-mp-cold", storageClass: "COLD",
			tailRules:            []string{"default-placement/COLD"},
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testReadPart(lab.In(t), c) })
	}
}

func testReadPart(lab *harness.Lab, c classCase) {
	// Given an object with a part of 5 MiB and one of 64 KiB in the storage class. COLD has
	// a pool of its own (setup.yaml). The object can be read as a whole.
	first, second := bytes.Repeat([]byte("1st part"), 5<<17), bytes.Repeat([]byte("2nd part"), 1<<13)
	lab.OwnBuckets(c.bucket)
	upload(lab, c.bucket, c.storageClass, first, second)
	requirePlacement(lab, c.bucket, c.tailRules)
	requireWhole(lab, c.bucket, c.storageClass, bytes.Join([][]byte{first, second}, nil))

	// When each part is read by its number with GET and HEAD, and also a third part, which
	// does not exist.
	one := readPart(lab, c.bucket, 1)
	two := readPart(lab, c.bucket, 2)
	three := readPart(lab, c.bucket, 3)
	requireInvalid(lab.T, three)

	// Then each read answers the part. The defect is reproduced if the gateway answers for
	// both parts that they do not exist either.
	if !c.reproducesOnAffected {
		requirePart(lab.T, one, first)
		requirePart(lab.T, two, second)
		return
	}
	switch {
	case one.isInvalid() && two.isInvalid():
		lab.Reproduced("GET answers 400 InvalidPart and HEAD answers 400 for both parts in COLD")
	case one.is(first) && two.is(second):
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the parts in COLD are neither both read nor both refused as invalid: %s; %s", one, two)
	}
}
