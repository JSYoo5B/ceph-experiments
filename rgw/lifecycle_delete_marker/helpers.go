package lifecycle_delete_marker

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "lc-marker-inventory"

// version is a version or a delete marker of a key. Latest tells whether it is the latest
// one of the key.
type version struct {
	Key    string
	ID     string `xml:"VersionId"`
	Latest bool   `xml:"IsLatest"`
}

// replaced returns the version as it is when the key has a later one.
func (v version) replaced() version {
	v.Latest = false
	return v
}

type (
	markers  []version
	versions []version
)

// listing is what S3 lists of the bucket.
type listing struct {
	XMLName   xml.Name `xml:"ListVersionsResult"`
	Truncated bool     `xml:"IsTruncated"`
	Markers   markers  `xml:"DeleteMarker"`
	Versions  versions `xml:"Version"`
}

// checkListing requires that a complete listing has exactly these delete markers and
// versions, with their IDs and with the right ones as the latest.
func checkListing(got listing, m markers, v versions) error {
	if got.Truncated || len(got.Versions) != len(v) || len(got.Markers) != len(m) {
		return fmt.Errorf("other versions are listed: %+v", got)
	}
	for _, want := range m {
		if !slices.Contains(got.Markers, want) {
			return fmt.Errorf("the delete marker %+v is missing in %+v", want, got)
		}
	}
	for _, want := range v {
		if !slices.Contains(got.Versions, want) {
			return fmt.Errorf("the version %+v is missing in %+v", want, got)
		}
	}
	return nil
}

// requireVersions requires that the bucket has exactly these delete markers and versions.
func requireVersions(lab *harness.Lab, m markers, v versions) {
	lab.T.Helper()
	var got listing
	if err := xml.Unmarshal(request(lab, http.MethodGet, "?versions", "", http.StatusOK).Body, &got); err != nil {
		lab.T.Fatal(err)
	}
	if err := checkListing(got, m, v); err != nil {
		lab.T.Fatal(err)
	}
}

// put stores a version of the key, which is then the latest one.
func put(lab *harness.Lab, key, data string) version {
	lab.T.Helper()
	return version{Key: key, ID: versionID(lab.T, request(lab, http.MethodPut, "/"+key, data, http.StatusOK)), Latest: true}
}

// deleteKey deletes the key without a version ID, which must create a delete marker.
func deleteKey(lab *harness.Lab, key string) version {
	lab.T.Helper()
	r := request(lab, http.MethodDelete, "/"+key, "", http.StatusNoContent)
	if r.Headers.Get("X-Amz-Delete-Marker") != "true" {
		lab.T.Fatalf("DELETE %s did not create a marker", key)
	}
	return version{Key: key, ID: versionID(lab.T, r), Latest: true}
}

func versionID(t *testing.T, r harness.S3Response) string {
	t.Helper()
	id := r.Headers.Get("X-Amz-Version-Id")
	if id == "" || id == "null" {
		t.Fatalf("%s returned no version ID", r.Operation)
	}
	return id
}

func putLifecycle(lab *harness.Lab, rules string) {
	lab.T.Helper()
	request(lab, http.MethodPut, "?lifecycle", rules, http.StatusOK)
}

func request(lab *harness.Lab, method, suffix, data string, status int) harness.S3Response {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", method, "/"+bucket+suffix, []byte(data), nil)
	harness.S3Require(lab.T, r, status)
	return r
}
