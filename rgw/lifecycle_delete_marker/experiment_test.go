package lifecycle_delete_marker

import (
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestExpiredDeleteMarkers observes which delete markers the lifecycle action
// ExpiredObjectDeleteMarker removes.
func TestExpiredDeleteMarkers(t *testing.T) {
	// Given a bucket with versioning. One key only has a delete marker, and another one has a
	// delete marker above a version with data. The key "witness" has two versions.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	harness.RGWSetVersioning(t, lab.Ctx, lab.S3, bucket, "Enabled")
	alone := deleteKey(lab, "marker/alone")
	held := put(lab, "marker/held", "underlying data")
	above := deleteKey(lab, "marker/held")
	old := put(lab, "witness", "old data")
	current := put(lab, "witness", "current data")
	requireVersions(lab, markers{alone, above}, versions{held.replaced(), old.replaced(), current})

	// When lifecycle runs once with ExpiredObjectDeleteMarker for both markers. A day lasts
	// two seconds (setup.yaml). Another rule expires the older version of the witness after
	// one day, which shows that lifecycle has processed the bucket.
	putLifecycle(lab, `<LifecycleConfiguration>
		<Rule><ID>markers</ID><Prefix>marker/</Prefix><Status>Enabled</Status><Expiration><ExpiredObjectDeleteMarker>true</ExpiredObjectDeleteMarker></Expiration></Rule>
		<Rule><ID>witness</ID><Prefix>witness</Prefix><Status>Enabled</Status><NoncurrentVersionExpiration><NoncurrentDays>1</NoncurrentDays></NoncurrentVersionExpiration></Rule>
		</LifecycleConfiguration>`)
	time.Sleep(4 * time.Second)
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "lc", "process", "--bucket", bucket)

	// Then only the delete marker without other versions and the older version of the witness
	// are gone. Any other version that is gone or left fails the test.
	requireVersions(lab, markers{above}, versions{held.replaced(), current})
	lab.Observe("delete marker without other versions", "removed")
	lab.Observe("delete marker above a data version", "kept")
}
