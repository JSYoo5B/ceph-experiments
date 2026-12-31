package radoslist_wrong_name_for_underscore_key

import (
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type keyCase struct {
	bucket, key string
	versioned   bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestRadosList compares the list of the RADOS objects of a bucket with those that exist.
func TestRadosList(t *testing.T) {
	// The cases share the cluster: each has a bucket of its own, and none changes the
	// cluster.
	lab := harness.Start(t)
	for name, c := range map[string]keyCase{
		"a versioned key without an underscore": {
			bucket: "tc-normal", key: "key", versioned: true,
			reproducesOnAffected: false,
		},
		"a key with an underscore": {
			bucket: "tc-plain", key: "_key", versioned: false,
			reproducesOnAffected: false,
		},
		"a versioned key with an underscore": {
			bucket: "tc-versioned", key: "_key", versioned: true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testRadosList(lab.In(t), c) })
	}
}

func testRadosList(lab *harness.Lab, c keyCase) {
	// Given a bucket with one object.
	lab.OwnBuckets(c.bucket)
	if c.versioned {
		harness.RGWSetVersioning(lab.T, lab.Ctx, lab.S3, c.bucket, "Enabled")
	}
	upload(lab, c.bucket, c.key)
	id := bucketID(lab, c.bucket)
	stored := storedObjects(lab, id)

	// When radosgw-admin bucket radoslist names the RADOS objects of the bucket.
	listed := listedObjects(lab, c.bucket)

	// Then it names exactly those that exist. The defect is reproduced if the head object is
	// not in the list. Its name has one more underscore than the key. The list can have a
	// name with two more instead. Quincy leaves it out, because it finds no such object.
	onlyStored, onlyListed := missingIn(listed, stored), missingIn(stored, listed)
	lab.T.Logf("listed %q, stored %q", listed, stored)
	if !c.reproducesOnAffected {
		requireNone(lab.T, onlyStored, onlyListed)
		return
	}
	head, wrong := id+"___key", id+"____key"
	switch {
	case len(onlyStored) == 0 && len(onlyListed) == 0:
		lab.NotReproduced()
	case slices.Equal(onlyStored, []string{head}) && (len(onlyListed) == 0 || slices.Equal(onlyListed, []string{wrong})):
		lab.Reproduced("the list does not have the head object of a versioned key with an underscore")
	default:
		lab.T.Fatalf("the list differs in another way: %q are not in the list, and %q do not exist", onlyStored, onlyListed)
	}
}
