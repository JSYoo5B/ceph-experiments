package radoslist_names_heads_of_delete_markers

import (
	"net/http"
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestDeleteMarker lists the RADOS objects of a bucket with a delete marker.
func TestDeleteMarker(t *testing.T) {
	// Given a versioned bucket with one object. bucket radoslist names exactly its RADOS
	// objects.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	harness.RGWSetVersioning(t, lab.Ctx, lab.S3, bucket, "Enabled")
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"/key", []byte("data"), nil), http.StatusOK)
	requireSame(t, compareListWithPool(lab))

	// When a delete without a version adds a delete marker.
	deleted := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodDelete, "/"+bucket+"/key", nil, nil)
	version := requireDeleteMarker(t, deleted)

	// Then the list still names exactly the RADOS objects. The defect is reproduced if it also
	// has the name of a head object for the delete marker, which does not exist.
	got := compareListWithPool(lab)
	head := idOfBucket(lab) + "__:" + version + "_key"
	switch {
	case slices.Equal(got.OnlyListed, []string{head}) && len(got.OnlyStored) == 0:
		lab.Reproduced("the list has a RADOS object for a delete marker")
	case got.none():
		lab.NotReproduced()
	default:
		t.Fatalf("the list and the pool differ in another way than by %q: %+v", head, got)
	}
}
