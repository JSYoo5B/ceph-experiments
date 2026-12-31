package lc_dm_expiration_page_boundary

import (
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestDeleteMarkerAtPageEnd runs lifecycle on a bucket in which the last entry of a page is
// a delete marker that hides an older version.
func TestDeleteMarkerAtPageEnd(t *testing.T) {
	// Given a versioned bucket, of which lifecycle reads 1000 entries at once. The delete
	// marker of "target" is entry 1000, and its older version entry 1001. "middle" is also
	// deleted, but both of its entries are in the first page. "z-alone" has only a marker.
	const page, data = 1000, "deleted data"
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	harness.RGWSetVersioning(t, lab.Ctx, lab.S3, bucket, "Enabled")
	for i := range page - 3 {
		put(lab, fmt.Sprintf("filler-%03d", i), "")
	}
	for _, key := range []string{"middle", "target"} {
		put(lab, key, data)
		remove(lab, key)
	}
	remove(lab, "z-alone")
	requireOneIndexShard(lab)
	requireEntriesAfter(t, list(lab), page-1, marker("target"), version("target"), marker("z-alone"))

	// When one lifecycle pass removes the delete markers without other versions. It keeps
	// the marker of "middle" and removes the one of "z-alone", so it has read both pages.
	runLifecycle(lab, "<Expiration><ExpiredObjectDeleteMarker>true</ExpiredObjectDeleteMarker></Expiration>")
	after := list(lab)
	requireAbsent(t, after, marker("z-alone"))
	requirePresent(t, after, marker("middle"))
	requireDeleted(t, read(lab, "middle"))

	// Then the marker of "target" is still there. The defect is reproduced if it is gone,
	// and the deleted data can be read again.
	kept, target := slices.Contains(after, marker("target")), read(lab, "target")
	switch {
	case !kept && target == answer{Status: http.StatusOK, Data: data}:
		lab.Reproduced("lifecycle removes a delete marker at the end of a page, and the deleted object is back")
	case kept && target == deleted:
		lab.NotReproduced()
	default:
		t.Fatalf("the deleted key at the end of the page: %+v, marker kept: %t", target, kept)
	}
}
