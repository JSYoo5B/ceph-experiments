package lc_expiration_removes_page_end_delete_marker

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	// page is the number of entries that lifecycle lists at once.
	page = 1000
	// deletedKey is the last key in the order of lifecycle, which reads one index shard
	// after another: its name puts it into the last of the 11 shards, and it sorts after the
	// other keys there, which begin with "key-0".
	deletedKey = "key-deleted-4"
)

func request(lab *harness.Lab, method, path, body string, status int) harness.S3Response {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", method, "/"+path, []byte(body), nil)
	harness.S3Require(lab.T, r, status)
	return r
}

func put(lab *harness.Lab, path, body string) {
	lab.T.Helper()
	request(lab, http.MethodPut, path, body, http.StatusOK)
}

// putObjects stores count objects, whose keys begin with "key-0".
func putObjects(lab *harness.Lab, bucket string, count int) {
	lab.T.Helper()
	for i := range count {
		put(lab, fmt.Sprintf("%s/key-%04d", bucket, i), "data")
	}
}

func putAndDelete(lab *harness.Lab, bucket, key string) {
	lab.T.Helper()
	put(lab, bucket+"/"+key, "deleted data")
	request(lab, http.MethodDelete, bucket+"/"+key, "", http.StatusNoContent)
}

// requireMarkerPlace requires that the first page of the versions of the keys ends with the
// delete marker, so that the deleted version follows on the next page, or that everything is
// on one page. It lists them without sorting, as lifecycle does.
func requireMarkerPlace(lab *harness.Lab, bucket string, endsPage bool) {
	lab.T.Helper()
	var first struct {
		Versions []struct{} `xml:"Version"`
		Markers  []string   `xml:"DeleteMarker>Key"`
		More     bool       `xml:"IsTruncated"`
	}
	body := request(lab, http.MethodGet, fmt.Sprintf("%s?allow-unordered=true&max-keys=%d&prefix=key-&versions", bucket, page), "", http.StatusOK).Body
	if err := xml.Unmarshal(body, &first); err != nil {
		lab.T.Fatal(err)
	}
	full := len(first.Versions) == page-1 && first.More
	if len(first.Markers) != 1 || first.Markers[0] != deletedKey || full != endsPage || first.More != endsPage {
		lab.T.Fatalf("condition not established: the first page has %d versions and the markers %v, more %t", len(first.Versions), first.Markers, first.More)
	}
}

func requireExpired(lab *harness.Lab, bucket, key string) {
	lab.T.Helper()
	if r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+bucket+"/"+key, nil, nil); r.Code != http.StatusNotFound {
		lab.T.Fatalf("control not established: %s in %s has the status %d after lifecycle", key, bucket, r.Code)
	}
}

// object is what a bucket shows about an object: whether it has a delete marker, and the
// status of a GET.
type object struct {
	Marker bool
	Status int
}

var (
	deleted  = object{Marker: true, Status: http.StatusNotFound}
	readable = object{Marker: false, Status: http.StatusOK}
)

func readObject(lab *harness.Lab, bucket, key string) object {
	lab.T.Helper()
	var list struct {
		Markers []string `xml:"DeleteMarker>Key"`
	}
	if err := xml.Unmarshal(request(lab, http.MethodGet, bucket+"?versions&prefix="+key, "", http.StatusOK).Body, &list); err != nil {
		lab.T.Fatal(err)
	}
	o := object{
		Marker: len(list.Markers) > 0,
		Status: harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+bucket+"/"+key, nil, nil).Code,
	}
	lab.T.Logf("%s in %s: %+v", key, bucket, o)
	return o
}

func requireDeleted(t *testing.T, o object) {
	t.Helper()
	if o != deleted {
		t.Fatalf("control not established: the deleted object: %+v", o)
	}
}
