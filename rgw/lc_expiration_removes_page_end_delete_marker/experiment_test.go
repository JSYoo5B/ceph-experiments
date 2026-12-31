package lc_expiration_removes_page_end_delete_marker

import (
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type markerCase struct {
	bucket string
	// objectsBefore is the number of objects that lifecycle lists before the delete marker.
	// It lists 1000 entries at once, which is a page.
	objectsBefore  int
	markerEndsPage bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestDeleteMarker runs lifecycle in a bucket with a deleted object.
func TestDeleteMarker(t *testing.T) {
	// The cases share the cluster: each has a bucket of its own, and lifecycle only runs for
	// this bucket.
	lab := harness.Start(t)
	for name, c := range map[string]markerCase{
		"the delete marker is in the middle of a page": {
			bucket: "tc-middle", objectsBefore: 9, markerEndsPage: false,
			reproducesOnAffected: false,
		},
		"the delete marker is the last entry of a page": {
			bucket: "tc-end", objectsBefore: 999, markerEndsPage: true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testDeleteMarker(lab.In(t), c) })
	}
}

func testDeleteMarker(lab *harness.Lab, c markerCase) {
	// Given a bucket with versioning and a deleted object, which has a delete marker above
	// its version. In the listing of lifecycle the marker comes after the other objects.
	lab.OwnBuckets(c.bucket)
	harness.RGWSetVersioning(lab.T, lab.Ctx, lab.S3, c.bucket, "Enabled")
	putObjects(lab, c.bucket, c.objectsBefore)
	putAndDelete(lab, c.bucket, deletedKey)
	requireMarkerPlace(lab, c.bucket, c.markerEndsPage)

	// When lifecycle runs with a rule that expires these objects after 1000 days, so that
	// none is old enough. A day lasts two seconds (setup.yaml). Another rule expires the
	// object "witness" after one day, which shows that lifecycle has processed the bucket.
	put(lab, c.bucket+"/witness", "data")
	put(lab, c.bucket+"?lifecycle", `<LifecycleConfiguration>
		<Rule><ID>keys</ID><Prefix>key-</Prefix><Status>Enabled</Status><Expiration><Days>1000</Days></Expiration></Rule>
		<Rule><ID>witness</ID><Prefix>witness</Prefix><Status>Enabled</Status><Expiration><Days>1</Days></Expiration></Rule>
		</LifecycleConfiguration>`)
	time.Sleep(4 * time.Second)
	harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "lc", "process", "--bucket", c.bucket)
	requireExpired(lab, c.bucket, "witness")

	// Then the object is still deleted. The defect is reproduced if its delete marker is
	// gone, so that the object can be read again.
	got := readObject(lab, c.bucket, deletedKey)
	if !c.reproducesOnAffected {
		requireDeleted(lab.T, got)
		return
	}
	switch got {
	case readable:
		lab.Reproduced("lifecycle removed the delete marker at the end of a page and the deleted object can be read")
	case deleted:
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the object is neither deleted nor back: %+v", got)
	}
}
