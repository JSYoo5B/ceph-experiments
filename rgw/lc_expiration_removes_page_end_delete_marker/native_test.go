package lc_expiration_removes_page_end_delete_marker_test

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	middle, end = "tc-middle", "tc-end"
	// page is the number of entries that lifecycle lists at once.
	page = 1000
	// deleted is the last key in the order of lifecycle, which reads one index
	// shard after another: its name puts it into the last of the 11 shards, and it
	// sorts after the other keys there, which begin with "key-0".
	deleted = "key-deleted-4"
	witness = "witness"
)

// The first rule is the one under observation. Its 1000 days last more than half
// an hour here. The second one expires the witness, which proves that the pass
// processed the bucket.
const rules = `<LifecycleConfiguration>
 <Rule><ID>keys</ID><Prefix>key-</Prefix><Status>Enabled</Status><Expiration><Days>1000</Days></Expiration></Rule>
 <Rule><ID>witness</ID><Prefix>witness</Prefix><Status>Enabled</Status><Expiration><Days>1</Days></Expiration></Rule>
 </LifecycleConfiguration>`

// TestDeleteMarkerAtPageEnd reports whether lifecycle removes a delete marker
// only because it is the last entry of a page.
func TestDeleteMarkerAtPageEnd(t *testing.T) {
	// Given two versioned buckets with a deleted object, whose delete marker is in
	// the middle of the first page of versions in one bucket and the last entry of
	// the page in the other.
	lab := harness.Start(t)
	lab.OwnBuckets(middle, end)
	fill(t, lab, middle, 9)
	fill(t, lab, end, page-1)
	requirePageEnd(t, lab)

	// When one lifecycle pass applies a rule that expires objects after 1000 days,
	// so that no object is old enough.
	for _, bucket := range []string{middle, end} {
		request(t, lab, http.MethodPut, bucket+"?lifecycle", rules, http.StatusOK)
	}
	// Two debug days ensure that the witness has aged a full day.
	time.Sleep(4 * time.Second)
	for _, bucket := range []string{middle, end} {
		harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "lc", "process", "--bucket", bucket)
		if r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+bucket+"/"+witness, nil, nil); r.Code != http.StatusNotFound {
			t.Fatalf("control not established: the witness in %s after the pass has status %d", bucket, r.Code)
		}
	}

	// Then the marker in the middle is still there. An affected version removes
	// the one at the end, so that the object is back, and a fixed one keeps it.
	lab.Report(judge(read(t, lab, middle), read(t, lab, end)))
}

// fill enables versioning in bucket and stores count objects, the witness and the
// object that it then deletes.
func fill(t *testing.T, lab *harness.Lab, bucket string, count int) {
	t.Helper()
	harness.RGWSetVersioning(t, lab.Ctx, lab.S3, bucket, "Enabled")
	for i := range count {
		request(t, lab, http.MethodPut, fmt.Sprintf("%s/key-%04d", bucket, i), "data", http.StatusOK)
	}
	request(t, lab, http.MethodPut, bucket+"/"+witness, "data", http.StatusOK)
	request(t, lab, http.MethodPut, bucket+"/"+deleted, "deleted data", http.StatusOK)
	request(t, lab, http.MethodDelete, bucket+"/"+deleted, "", http.StatusNoContent)
}

// requirePageEnd requires that the first page of the versions that the rule
// covers ends with the delete marker and that the deleted version follows it. It
// lists them without sorting, as lifecycle does.
func requirePageEnd(t *testing.T, lab *harness.Lab) {
	t.Helper()
	var first struct {
		Versions []struct{} `xml:"Version"`
		Markers  []string   `xml:"DeleteMarker>Key"`
		More     bool       `xml:"IsTruncated"`
	}
	body := request(t, lab, http.MethodGet, fmt.Sprintf("%s?allow-unordered=true&max-keys=%d&prefix=key-&versions", end, page), "", http.StatusOK).Body
	if err := xml.Unmarshal(body, &first); err != nil {
		t.Fatal(err)
	}
	if len(first.Versions) != page-1 || len(first.Markers) != 1 || first.Markers[0] != deleted || !first.More {
		t.Fatalf("condition not established: the first page has %d versions and the markers %v, more %t", len(first.Versions), first.Markers, first.More)
	}
}

// read gets the deleted object and looks for its delete marker.
func read(t *testing.T, lab *harness.Lab, bucket string) state {
	t.Helper()
	var list struct {
		Markers []string `xml:"DeleteMarker>Key"`
	}
	if err := xml.Unmarshal(request(t, lab, http.MethodGet, bucket+"?versions&prefix="+deleted, "", http.StatusOK).Body, &list); err != nil {
		t.Fatal(err)
	}
	s := state{
		Marker: len(list.Markers) > 0,
		Status: harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+bucket+"/"+deleted, nil, nil).Code,
	}
	t.Logf("%s: %+v", bucket, s)
	return s
}

func request(t *testing.T, lab *harness.Lab, method, path, body string, status int) harness.S3Response {
	t.Helper()
	r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", method, "/"+path, []byte(body), nil)
	harness.S3Require(t, r, status)
	return r
}
