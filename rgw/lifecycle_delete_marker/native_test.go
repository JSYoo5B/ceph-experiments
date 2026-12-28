package lifecycle_delete_marker_test

import (
	"encoding/xml"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "lc-marker-inventory"

// The first rule is the one under observation. The second expires the older
// version of the witness, which proves that the pass processed the bucket.
const rules = `<LifecycleConfiguration>
 <Rule><ID>markers</ID><Prefix>marker/</Prefix><Status>Enabled</Status><Expiration><ExpiredObjectDeleteMarker>true</ExpiredObjectDeleteMarker></Expiration></Rule>
 <Rule><ID>witness</ID><Prefix>witness</Prefix><Status>Enabled</Status><NoncurrentVersionExpiration><NoncurrentDays>1</NoncurrentDays></NoncurrentVersionExpiration></Rule>
 </LifecycleConfiguration>`

// TestRGWLifecycleDeleteMarker observes which delete markers the lifecycle
// action ExpiredObjectDeleteMarker removes.
func TestRGWLifecycleDeleteMarker(t *testing.T) {
	// Given a versioned bucket with a delete marker that is the only version of
	// its key, a delete marker above a data version, and a witness with two
	// versions.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	harness.RGWSetVersioning(t, lab.Ctx, lab.S3, bucket, "Enabled")
	alone := remove(t, lab, "marker/alone")
	held := put(t, lab, "marker/held", "underlying data", false)
	above := remove(t, lab, "marker/held")
	old := put(t, lab, "witness", "old data", false)
	current := put(t, lab, "witness", "current data", true)
	requireInventory(t, lab, []version{alone, above}, []version{held, old, current})

	// When one lifecycle pass applies ExpiredObjectDeleteMarker to both markers
	// and expires the older version of the witness.
	runLifecycle(t, lab, rules)

	// Then the lone marker is gone, and the one above a data version is left.
	requireInventory(t, lab, []version{above}, []version{held, current})
	lab.Observe("delete marker without other versions", "removed")
	lab.Observe("delete marker above a data version", "kept")
}

// put writes a version of key. latest tells whether it stays the latest one.
func put(t *testing.T, lab *harness.Lab, key, data string, latest bool) version {
	t.Helper()
	return version{key, versionID(t, request(t, lab, http.MethodPut, "/"+key, data, http.StatusOK)), latest}
}

// remove deletes key without a version ID, which must create a delete marker.
func remove(t *testing.T, lab *harness.Lab, key string) version {
	t.Helper()
	r := request(t, lab, http.MethodDelete, "/"+key, "", http.StatusNoContent)
	id := versionID(t, r)
	if r.Headers.Get("X-Amz-Delete-Marker") != "true" {
		t.Fatalf("DELETE %s did not create a marker", key)
	}
	return version{key, id, true}
}

func versionID(t *testing.T, r harness.S3Response) string {
	t.Helper()
	id := r.Headers.Get("X-Amz-Version-Id")
	if id == "" || id == "null" {
		t.Fatalf("%s returned no version ID", r.Operation)
	}
	return id
}

// runLifecycle installs rules and runs one lifecycle pass. setup.yaml shortens a
// day to two seconds and disables the passes in the background.
func runLifecycle(t *testing.T, lab *harness.Lab, rules string) {
	t.Helper()
	request(t, lab, http.MethodPut, "?lifecycle", rules, http.StatusOK)
	// Two debug days ensure the witness's noncurrent version has aged a full day.
	time.Sleep(4 * time.Second)
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "lc", "process", "--bucket", bucket)
}

// requireInventory requires that the bucket holds exactly markers and data.
func requireInventory(t *testing.T, lab *harness.Lab, markers, data []version) {
	t.Helper()
	var got listing
	if err := xml.Unmarshal(request(t, lab, http.MethodGet, "?versions", "", http.StatusOK).Body, &got); err != nil {
		t.Fatal(err)
	}
	if err := checkInventory(got, markers, data); err != nil {
		t.Fatal(err)
	}
}

func request(t *testing.T, lab *harness.Lab, method, suffix, data string, status int) harness.S3Response {
	t.Helper()
	r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", method, "/"+bucket+suffix, []byte(data), nil)
	harness.S3Require(t, r, status)
	return r
}
