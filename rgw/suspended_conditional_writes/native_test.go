package suspended_conditional_writes_test

import (
	"bytes"
	"context"
	"encoding/xml"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	neverVersionedBucket = "/tc-cond-never-versioned"
	suspendedBucket      = "/tc-cond-suspended"
)

// TestRGWSuspendedConditionalWrites reports whether RGW refuses conditional
// writes whose condition holds after the versioning of a bucket was suspended.
func TestRGWSuspendedConditionalWrites(t *testing.T) {
	// Given a gateway that handles every conditional write in a bucket that was
	// never versioned, and a bucket with suspended versioning whose keys each
	// have a version from before the suspension.
	lab := harness.Start(t)
	lab.OwnBuckets(neverVersionedBucket, suspendedBucket)
	c := condCase{lab: lab}
	put, multipart := condWriter{"put", c.put}, condWriter{"multipart", c.multipart}
	c.requireConditionsHonored(t, put)
	c.requireConditionsHonored(t, multipart)
	keys := c.suspendWithVersions(t, put, multipart)

	// When PUT and CompleteMultipartUpload each write to their key with
	// If-Match and If-None-Match, before and after its deletion.
	var writes []condWrite
	for _, key := range keys {
		writes = append(writes, c.writeSuspended(t, key)...)
	}

	// Then an affected version answers 412 to writes whose condition holds, and
	// a fixed one answers all as in the bucket that was never versioned.
	lab.Report(judgeWrites(writes...))
}

type condCase struct{ lab *harness.Lab }

// condWriter writes data to path with one optional precondition header.
type condWriter struct {
	name  string
	write func(t *testing.T, path string, data []byte, header, value string) condResult
}

// condKey is a key with one version from before the suspension, for one writer.
type condKey struct {
	writer    condWriter
	versionID string
	etag      string
}

func (k condKey) path() string { return suspendedBucket + "/" + k.writer.name }

// requireConditionsHonored is the control in the bucket that was never
// versioned: w can create a fresh key once, and every write of the sequence has
// the answer that S3 defines.
func (c condCase) requireConditionsHonored(t *testing.T, w condWriter) {
	t.Helper()
	path := neverVersionedBucket + "/" + w.name
	initial := []byte(path + " v1")
	harness.S3Require(t, c.signed(t, http.MethodPut, path, initial, nil), http.StatusOK)
	c.requireCreateOnce(t, w, neverVersionedBucket+"/fresh-"+w.name)
	c.sequence(t, w, path, initial, false)
	c.requireNoPendingUploads(t, neverVersionedBucket)
}

// suspendWithVersions writes a key for each writer while versioning is enabled
// and then suspends it. Each key must keep that version as its only and latest
// one, and each writer must be able to create a fresh key once.
func (c condCase) suspendWithVersions(t *testing.T, writers ...condWriter) []condKey {
	t.Helper()
	harness.RGWSetVersioning(t, c.lab.Ctx, c.lab.S3, suspendedBucket, "Enabled")
	var keys []condKey
	for _, w := range writers {
		key := condKey{writer: w}
		r := c.signed(t, http.MethodPut, key.path(), []byte(key.path()+" v1"), nil)
		harness.S3Require(t, r, http.StatusOK)
		if key.versionID = r.Headers.Get("X-Amz-Version-Id"); key.versionID == "" || key.versionID == "null" {
			t.Fatalf("condition not established: %s written while versioning was enabled has version %q", key.path(), key.versionID)
		}
		keys = append(keys, key)
	}
	harness.RGWSetVersioning(t, c.lab.Ctx, c.lab.S3, suspendedBucket, "Suspended")
	for i, key := range keys {
		name := key.writer.name
		versions, markers := c.versions(t, suspendedBucket, name)
		if len(versions) != 1 || len(markers) != 0 || versions[0].Key != name || versions[0].VersionID != key.versionID || !versions[0].IsLatest {
			t.Fatalf("condition not established: %s is not a single latest version %q", key.path(), key.versionID)
		}
		keys[i].etag = versions[0].ETag
		c.requireCreateOnce(t, key.writer, suspendedBucket+"/fresh-"+name)
	}
	return keys
}

// writeSuspended runs the sequence on key and requires that the version from
// before the suspension survived it.
func (c condCase) writeSuspended(t *testing.T, key condKey) []condWrite {
	t.Helper()
	writes := c.sequence(t, key.writer, key.path(), []byte(key.path()+" v1"), true)
	c.requireKept(t, key, writes[len(writes)-1].After)
	c.requireNoPendingUploads(t, suspendedBucket)
	return writes
}

// sequence sends the conditional writes to path, which holds initial, and
// deletes the key in between. It stops at an answer that is neither the
// expected one nor the symptom, because each write depends on the one before.
func (c condCase) sequence(t *testing.T, w condWriter, path string, initial []byte, suspended bool) []condWrite {
	t.Helper()
	current := c.get(t, path)
	if !bytes.Equal(current.Data, initial) {
		t.Fatalf("condition not established: %s does not hold its initial bytes", path)
	}
	var writes []condWrite
	step := func(name string, data []byte, header, value string, want condResult) {
		t.Helper()
		r := w.write(t, path, data, header, value)
		after := c.get(t, path)
		t.Logf("RGW_COND step=%s %s=%q status=%d code=%s etag=%s version=%q present=%t", name, header, value, r.Code, r.ErrCode, after.ETag, after.VersionID, after.Data != nil)
		write := condWrite{Name: path + " " + name, Suspended: suspended, Got: r, Want: want, Before: current, After: after, Payload: data}
		if _, err := judgeWrites(write); err != nil {
			t.Fatal(err)
		}
		writes = append(writes, write)
		current = after
	}
	accepted := condResult{http.StatusOK, ""}
	refused := condResult{http.StatusPreconditionFailed, "PreconditionFailed"}
	step("existing-if-none-match", []byte("refused duplicate"), "If-None-Match", "*", refused)
	step("existing-if-match", []byte(path+" v2"), "If-Match", current.ETag, accepted)
	step("wrong-if-match", []byte("refused wrong etag"), "If-Match", condWrongETag, refused)

	lastTag := current.ETag
	c.deleteKey(t, path, suspended)
	current = condObject{}

	step("deleted-if-match", []byte("refused missing key"), "If-Match", lastTag, condResult{http.StatusNotFound, "NoSuchKey"})
	step("deleted-if-none-match", []byte(path+" v3"), "If-None-Match", "*", accepted)
	if current.Data == nil {
		t.Logf("RGW_COND steps duplicate-if-none-match and subsequent-if-match not reached: the key has no current version")
		return writes
	}
	step("duplicate-if-none-match", []byte("refused second create"), "If-None-Match", "*", refused)
	step("subsequent-if-match", []byte(path+" v4"), "If-Match", current.ETag, accepted)
	return writes
}

// deleteKey deletes path and requires that it has no current version. In the
// suspended bucket that must be the work of a null delete marker.
func (c condCase) deleteKey(t *testing.T, path string, suspended bool) {
	t.Helper()
	deleted := c.signed(t, http.MethodDelete, path, nil, nil)
	harness.S3Require(t, deleted, http.StatusNoContent)
	marker := deleted.Headers.Get("X-Amz-Delete-Marker")
	t.Logf("RGW_COND step=delete status=%d delete_marker=%q version=%q", deleted.Code, marker, deleted.Headers.Get("X-Amz-Version-Id"))
	if suspended && (marker != "true" || deleted.Headers.Get("X-Amz-Version-Id") != "null") {
		t.Fatalf("condition not established: DELETE on the suspended bucket did not write a null delete marker")
	}
	if c.get(t, path).Data != nil {
		t.Fatal("the deleted key still has a current version")
	}
}

// requireCreateOnce requires that w can create a fresh key once and that a
// duplicate conditional create is refused.
func (c condCase) requireCreateOnce(t *testing.T, w condWriter, path string) {
	t.Helper()
	created := w.write(t, path, []byte("fresh"), "If-None-Match", "*")
	first := c.get(t, path)
	duplicate := w.write(t, path, []byte("fresh duplicate"), "If-None-Match", "*")
	t.Logf("RGW_COND control=%s create=%d duplicate=%d %s", path, created.Code, duplicate.Code, duplicate.ErrCode)
	_, err := judgeWrites(condWrite{Name: path, Got: duplicate, Want: condResult{http.StatusPreconditionFailed, "PreconditionFailed"},
		Before: first, After: c.get(t, path), Payload: []byte("fresh duplicate")})
	if created != (condResult{http.StatusOK, ""}) || !bytes.Equal(first.Data, []byte("fresh")) || err != nil {
		t.Fatalf("control not established: create-once on %s answered %d then %d (%v)", path, created.Code, duplicate.Code, err)
	}
}

// requireKept requires that the version from before the suspension survived
// every write below the null entry that a GET reads as final.
func (c condCase) requireKept(t *testing.T, key condKey, final condObject) {
	t.Helper()
	name, path := key.writer.name, key.path()
	versions, markers := c.versions(t, suspendedBucket, name)
	var kept, null []condVersion
	for _, v := range versions {
		if v.Key != name {
			t.Fatalf("unexpected key %q", v.Key)
		}
		if v.VersionID == key.versionID {
			kept = append(kept, v)
		} else {
			null = append(null, v)
		}
	}
	if len(kept) != 1 || kept[0].IsLatest || kept[0].ETag != key.etag {
		t.Errorf("version %q of %s: %+v, want it kept and not latest", key.versionID, path, kept)
	}
	switch {
	case final.Data != nil && (len(null) != 1 || len(markers) != 0 || null[0].VersionID != "null" || !null[0].IsLatest || null[0].ETag != final.ETag):
		t.Errorf("%s: listing %+v %+v, want one latest null version with ETag %s", path, null, markers, final.ETag)
	case final.Data == nil && (len(null) != 0 || len(markers) != 1 || markers[0].Key != name || markers[0].VersionID != "null" || !markers[0].IsLatest):
		t.Errorf("%s: listing %+v %+v, want one latest null delete marker", path, null, markers)
	}
}

func (c condCase) signed(t *testing.T, method, path string, payload []byte, headers http.Header) harness.S3Response {
	t.Helper()
	return harness.S3Do(t, c.lab.Ctx, c.lab.S3, "s3", method, path, payload, headers)
}

func (c condCase) get(t *testing.T, path string) condObject {
	t.Helper()
	r := c.signed(t, http.MethodGet, path, nil, nil)
	switch {
	case r.Code == http.StatusOK:
		etag := r.Headers.Get("ETag")
		if !condValidator(etag) {
			// Every If-Match step uses the ETag of the last GET, so a
			// missing one would credit an unconditional write.
			t.Fatalf("condition not established: fresh GET %s returned ETag %q, not a quoted strong validator", path, etag)
		}
		return condObject{Data: r.Body, ETag: etag, VersionID: r.Headers.Get("X-Amz-Version-Id")}
	case r.Code == http.StatusNotFound && harness.S3ErrorCode(r.Body) == "NoSuchKey":
		return condObject{}
	default:
		t.Fatalf("fresh GET %s: status=%d code=%s", path, r.Code, harness.S3ErrorCode(r.Body))
		return condObject{}
	}
}

type condVersion struct {
	Key       string `xml:"Key"`
	VersionID string `xml:"VersionId"`
	ETag      string `xml:"ETag"`
	IsLatest  bool   `xml:"IsLatest"`
}

func (c condCase) versions(t *testing.T, bucket, key string) (versions, markers []condVersion) {
	t.Helper()
	r := c.signed(t, http.MethodGet, bucket+"?versions&prefix="+url.QueryEscape(key), nil, nil)
	harness.S3Require(t, r, http.StatusOK)
	var listing struct {
		IsTruncated bool          `xml:"IsTruncated"`
		Versions    []condVersion `xml:"Version"`
		Markers     []condVersion `xml:"DeleteMarker"`
	}
	if err := xml.Unmarshal(r.Body, &listing); err != nil || listing.IsTruncated {
		t.Fatalf("version listing of %s/%s: truncated=%t %v", bucket, key, listing.IsTruncated, err)
	}
	t.Logf("RGW_COND versions bucket=%s key=%s versions=%+v markers=%+v", bucket, key, listing.Versions, listing.Markers)
	return listing.Versions, listing.Markers
}

func (c condCase) put(t *testing.T, path string, data []byte, header, value string) condResult {
	t.Helper()
	h := http.Header{}
	if header != "" {
		h.Set(header, value)
	}
	r := c.signed(t, http.MethodPut, path, data, h)
	return condResult{Code: r.Code, ErrCode: harness.S3ErrorCode(r.Body)}
}

// multipart uploads data as the single part of a new upload and sends the
// precondition with CompleteMultipartUpload. An upload whose completion is
// refused is aborted, so no part outlives its step.
func (c condCase) multipart(t *testing.T, path string, data []byte, header, value string) condResult {
	t.Helper()
	u := harness.S3StartUpload(t, c.lab.Ctx, c.lab.S3, path, nil)
	completed := false
	defer func() {
		if completed {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		abort := harness.S3Do(t, ctx, c.lab.S3, "s3", http.MethodDelete, u.URL, nil, nil)
		harness.S3Require(t, abort, http.StatusNoContent)
	}()
	u.Part(t, data, nil)
	h := http.Header{}
	if header != "" {
		h.Set(header, value)
	}
	done := c.signed(t, http.MethodPost, u.URL, u.Completion(), h)
	result := condResult{Code: done.Code, ErrCode: harness.S3ErrorCode(done.Body)}
	if done.Code == http.StatusOK {
		// Multipart completion can carry an error in a 200 response.
		var reply struct {
			XMLName xml.Name `xml:"CompleteMultipartUploadResult"`
		}
		if err := xml.Unmarshal(done.Body, &reply); err != nil {
			t.Fatalf("complete %s: %v", path, err)
		}
		completed = true
	}
	return result
}

// requireNoPendingUploads fails when an upload the test started is still
// pending in bucket.
func (c condCase) requireNoPendingUploads(t *testing.T, bucket string) {
	t.Helper()
	r := c.signed(t, http.MethodGet, bucket+"?uploads", nil, nil)
	harness.S3Require(t, r, http.StatusOK)
	var pending struct {
		XMLName     xml.Name `xml:"ListMultipartUploadsResult"`
		IsTruncated bool
		Uploads     []struct {
			Key string `xml:"Key"`
			ID  string `xml:"UploadId"`
		} `xml:"Upload"`
	}
	if err := xml.Unmarshal(r.Body, &pending); err != nil || pending.IsTruncated || len(pending.Uploads) != 0 {
		t.Errorf("pending uploads in %s: %+v (%v)", bucket, pending.Uploads, err)
	}
}
