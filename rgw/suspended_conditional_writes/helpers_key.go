package suspended_conditional_writes

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// wrongETag is a well-formed ETag that no object of the test has.
const wrongETag = `"00000000000000000000000000000000"`

// etagPattern is the ETag that RGW returns for an object: the quoted MD5 of a
// single PUT, or of the ETags of the parts with their number for a multipart
// upload.
var etagPattern = regexp.MustCompile(`^"[0-9a-f]{32}(?:-[1-9][0-9]{0,4})?"$`)

// validETag reports whether an ETag can be the value of If-Match. A gateway can
// ignore a condition with an empty or malformed value and still answer 200.
func validETag(etag string) bool {
	return etagPattern.MatchString(etag) && etag != wrongETag
}

// object is what a GET returns. It is empty if the key has no current version.
type object struct {
	Data      []byte
	ETag      string
	VersionID string
}

func (o object) exists() bool { return o.Data != nil }

func (o object) equal(other object) bool {
	return bytes.Equal(o.Data, other.Data) && o.ETag == other.ETag && o.VersionID == other.VersionID
}

func readObject(lab *harness.Lab, path string) object {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, path, nil, nil)
	code := harness.S3ErrorCode(r.Body)
	switch {
	case r.Code == http.StatusOK:
		etag := r.Headers.Get("ETag")
		if !validETag(etag) {
			lab.T.Fatalf("condition not established: GET %s returns the ETag %q, which cannot be a condition", path, etag)
		}
		return object{Data: r.Body, ETag: etag, VersionID: r.Headers.Get("X-Amz-Version-Id")}
	case r.Code != http.StatusNotFound || code != "NoSuchKey":
		lab.T.Fatalf("GET %s: status %d %s", path, r.Code, code)
	}
	return object{}
}

// sent is a conditional write of a key with its answer.
type sent struct {
	Condition string
	Got, Want answer
}

// key is a key of a bucket that is written with conditions.
type key struct {
	lab          *harness.Lab
	bucket, name string
	send         sendFunc
	// firstVersion is the version of the first write, if the bucket has versioning.
	firstVersion, firstETag string
	// now is what a GET returned after the last write.
	now    object
	writes []sent
}

func (k *key) path() string { return k.bucket + "/" + k.name }

// createKey writes the first version with a plain PUT.
func createKey(lab *harness.Lab, bucket, name string, send sendFunc) *key {
	lab.T.Helper()
	k := &key{lab: lab, bucket: bucket, name: name, send: send}
	data := []byte("first version")
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, k.path(), data, nil)
	harness.S3Require(lab.T, r, http.StatusOK)
	k.firstVersion = r.Headers.Get("X-Amz-Version-Id")
	k.now = readObject(lab, k.path())
	k.firstETag = k.now.ETag
	if !bytes.Equal(k.now.Data, data) {
		lab.T.Fatalf("condition not established: %s does not have the data of its first version", k.path())
	}
	return k
}

// write writes new data with a condition and keeps the answer together with the one that S3
// defines. An accepted write must be readable, and a refused one must change nothing.
func (k *key) write(header, value string, want answer) {
	k.lab.T.Helper()
	data := []byte(fmt.Sprintf("conditional write %d", len(k.writes)+1))
	got := k.send(k.lab, k.path(), data, http.Header{header: {value}})
	after := readObject(k.lab, k.path())
	k.lab.T.Logf("%s: %s: %s: %+v, want %+v, then version %q with ETag %s", k.path(), header, value, got, want, after.VersionID, after.ETag)
	requireEffect(k.lab.T, k.path(), got, data, k.now, after)
	k.writes = append(k.writes, sent{Condition: header + ": " + value, Got: got, Want: want})
	k.now = after
}

func requireEffect(t *testing.T, path string, got answer, data []byte, before, after object) {
	t.Helper()
	switch {
	case got.Status == http.StatusOK && !bytes.Equal(after.Data, data):
		t.Fatalf("an accepted write of %s is not readable: %+v", path, after)
	case got.Status != http.StatusOK && !after.equal(before):
		t.Fatalf("a write with the answer %+v changed %s: %+v, before %+v", got, path, after, before)
	}
}

// wrongAnswers returns the writes without the answer that S3 defines.
func (k *key) wrongAnswers() []sent {
	var wrong []sent
	for _, w := range k.writes {
		if w.Got != w.Want {
			wrong = append(wrong, w)
		}
	}
	return wrong
}

func allRefused(writes []sent) bool {
	for _, w := range writes {
		if w.Got != refused {
			return false
		}
	}
	return true
}

func requireNone(t *testing.T, wrong []sent) {
	t.Helper()
	if len(wrong) != 0 {
		t.Fatalf("control not established: conditional writes without versioning have wrong answers: %+v", wrong)
	}
}

// delete deletes the key. With suspended versioning this must add a delete marker with the
// version null.
func (k *key) delete(suspended bool) {
	k.lab.T.Helper()
	r := harness.S3Do(k.lab.T, k.lab.Ctx, k.lab.S3, "s3", http.MethodDelete, k.path(), nil, nil)
	harness.S3Require(k.lab.T, r, http.StatusNoContent)
	marker, version := r.Headers.Get("X-Amz-Delete-Marker"), r.Headers.Get("X-Amz-Version-Id")
	if suspended && (marker != "true" || version != "null") {
		k.lab.T.Fatalf("condition not established: the DELETE added no null delete marker: marker %q, version %q", marker, version)
	}
	if k.now = readObject(k.lab, k.path()); k.now.exists() {
		k.lab.T.Fatalf("condition not established: the deleted key %s still has a current version", k.path())
	}
}

type version struct {
	Key       string `xml:"Key"`
	VersionID string `xml:"VersionId"`
	ETag      string `xml:"ETag"`
	IsLatest  bool   `xml:"IsLatest"`
}

// versions lists the versions and the delete markers of the key.
func (k *key) versions() (versions, markers []version) {
	k.lab.T.Helper()
	r := harness.S3Do(k.lab.T, k.lab.Ctx, k.lab.S3, "s3", http.MethodGet, k.bucket+"?versions&prefix="+url.QueryEscape(k.name), nil, nil)
	harness.S3Require(k.lab.T, r, http.StatusOK)
	var listing struct {
		IsTruncated bool      `xml:"IsTruncated"`
		Versions    []version `xml:"Version"`
		Markers     []version `xml:"DeleteMarker"`
	}
	if err := xml.Unmarshal(r.Body, &listing); err != nil || listing.IsTruncated {
		k.lab.T.Fatalf("version listing of %s: truncated %t, %v", k.path(), listing.IsTruncated, err)
	}
	k.lab.T.Logf("%s: versions %+v, delete markers %+v", k.path(), listing.Versions, listing.Markers)
	return listing.Versions, listing.Markers
}

// requireOnlyFirstVersion requires that the version from before the suspension is the only
// one.
func (k *key) requireOnlyFirstVersion() {
	k.lab.T.Helper()
	versions, markers := k.versions()
	want := version{Key: k.name, VersionID: k.firstVersion, ETag: k.firstETag, IsLatest: true}
	if k.firstVersion == "" || k.firstVersion == "null" || len(versions) != 1 || len(markers) != 0 || versions[0] != want {
		k.lab.T.Fatalf("condition not established: %s has the versions %+v and delete markers %+v, want only %+v", k.path(), versions, markers, want)
	}
}

// requireFirstVersionKept requires that the version from before the suspension is still
// there, below the null version or the null delete marker that the writes have left.
func (k *key) requireFirstVersionKept() {
	k.lab.T.Helper()
	versions, markers := k.versions()
	kept := version{Key: k.name, VersionID: k.firstVersion, ETag: k.firstETag}
	latest := version{Key: k.name, VersionID: "null", ETag: k.now.ETag, IsLatest: true}
	left := map[version]int{}
	for _, v := range append(versions, markers...) {
		left[v]++
	}
	wantVersions, wantMarkers := 2, 0
	if !k.now.exists() {
		wantVersions, wantMarkers = 1, 1
	}
	if len(versions) != wantVersions || len(markers) != wantMarkers || left[kept] != 1 || left[latest] != 1 {
		k.lab.T.Fatalf("%s has the versions %+v and delete markers %+v, want %+v below %+v", k.path(), versions, markers, kept, latest)
	}
}
