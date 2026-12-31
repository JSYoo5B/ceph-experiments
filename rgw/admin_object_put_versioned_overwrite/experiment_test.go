package admin_object_put_versioned_overwrite

import (
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type uploadCase struct {
	// upload stores the second and the third version of the key.
	upload func(lab *harness.Lab, key, data string)
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestUploadToVersionedBucket uploads a key three times to a bucket with versioning.
func TestUploadToVersionedBucket(t *testing.T) {
	// The cases share the bucket: each has a key of its own, and none changes the bucket.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	harness.RGWSetVersioning(t, lab.Ctx, lab.S3, bucket, "Enabled")
	for name, c := range map[string]uploadCase{
		"with S3": {
			upload:               putWithS3,
			reproducesOnAffected: false,
		},
		"with radosgw-admin object put": {
			upload:               putWithAdmin,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testUpload(lab.In(t), c) })
	}
}

func testUpload(lab *harness.Lab, c uploadCase) {
	// Given a key whose first version was uploaded with S3.
	key := keyOf(lab.T)
	putWithS3(lab, key, "first data")

	// When it is uploaded two more times.
	c.upload(lab, key, "second data")
	afterSecond := readVersions(lab, key)
	c.upload(lab, key, "third data")
	afterThird := readVersions(lab, key)

	// Then each upload has added a version with an ID of its own. The defect is reproduced
	// if the last two both went to the version "null", so that the third upload has replaced
	// the data of the second.
	first, second, third := version{Data: "first data"}, version{Data: "second data"}, version{Data: "third data"}
	if !c.reproducesOnAffected {
		requireVersions(lab.T, afterThird, third, second, first)
		return
	}
	switch {
	case slices.Equal(afterSecond, []version{second.withNullID(), first}) && slices.Equal(afterThird, []version{third.withNullID(), first}):
		lab.Reproduced("radosgw-admin object put replaces the current version in a versioned bucket")
	case slices.Equal(afterSecond, []version{second, first}) && slices.Equal(afterThird, []version{third, second, first}):
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the uploads neither added two versions nor replaced one: %+v, then %+v", afterSecond, afterThird)
	}
}
