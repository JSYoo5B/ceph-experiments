package rgw_suspended_conditional_writes_test

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	ceph "github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

// condResult is the native answer to one conditional write.
type condResult struct {
	Code    int
	ErrCode string
}

// condWriter writes data to path with one optional precondition header.
type condWriter func(t *testing.T, path string, data []byte, header, value string) condResult

// condObject is what a fresh signed GET of a key returns; Data is nil when
// the key has no current version (404 NoSuchKey).
type condObject struct {
	Data      []byte
	ETag      string
	VersionID string
}

type condCase struct {
	ctx    context.Context
	client harness.S3HTTPClient
}

func (c condCase) signed(t *testing.T, method, path string, payload []byte, headers http.Header) harness.RGWBackendResponse {
	t.Helper()
	return harness.RGWBackendSigned(t, c.ctx, c.client, "s3", method, path, payload, headers)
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
	case r.Code == http.StatusNotFound && harness.RGWBackendErrorCode(r.Body) == "NoSuchKey":
		return condObject{}
	default:
		t.Fatalf("fresh GET %s: status=%d code=%s", path, r.Code, harness.RGWBackendErrorCode(r.Body))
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
	harness.RGWBackendRequire(t, r, http.StatusOK)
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
	return condResult{Code: r.Code, ErrCode: harness.RGWBackendErrorCode(r.Body)}
}

// multipart uploads data as the single part of a new upload and sends the
// precondition with CompleteMultipartUpload. An upload whose completion is
// refused is aborted, so no part outlives its step.
func (c condCase) multipart(t *testing.T, path string, data []byte, header, value string) condResult {
	t.Helper()
	started := c.signed(t, http.MethodPost, path+"?uploads", nil, nil)
	harness.RGWBackendRequire(t, started, http.StatusOK)
	var upload struct {
		ID string `xml:"UploadId"`
	}
	if err := xml.Unmarshal(started.Body, &upload); err != nil || upload.ID == "" {
		t.Fatalf("multipart upload ID for %s: %v", path, err)
	}
	id := url.QueryEscape(upload.ID)
	completed := false
	defer func() {
		if completed {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		abort := harness.RGWBackendSigned(t, ctx, c.client, "s3", http.MethodDelete, path+"?uploadId="+id, nil, nil)
		harness.RGWBackendRequire(t, abort, http.StatusNoContent)
	}()
	part := c.signed(t, http.MethodPut, path+"?partNumber=1&uploadId="+id, data, nil)
	harness.RGWBackendRequire(t, part, http.StatusOK)
	completion := fmt.Sprintf("<CompleteMultipartUpload><Part><PartNumber>1</PartNumber><ETag>%s</ETag></Part></CompleteMultipartUpload>", part.Headers.Get("ETag"))
	h := http.Header{}
	if header != "" {
		h.Set(header, value)
	}
	done := c.signed(t, http.MethodPost, path+"?uploadId="+id, []byte(completion), h)
	result := condResult{Code: done.Code, ErrCode: harness.RGWBackendErrorCode(done.Body)}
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
	harness.RGWBackendRequire(t, r, http.StatusOK)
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

// judgeWrite admits only the OLH symptom. A refused write must leave the
// same version readable, even if the response itself is unexpected.
func judgeWrite(suspended bool, got, want condResult, before, after condObject, payload []byte) (bool, error) {
	if got.Code == http.StatusOK {
		if !bytes.Equal(after.Data, payload) {
			return false, fmt.Errorf("accepted bytes did not read back")
		}
	} else if !bytes.Equal(after.Data, before.Data) || after.ETag != before.ETag || after.VersionID != before.VersionID {
		return false, fmt.Errorf("refused write changed the key")
	}
	if got == want {
		return false, nil
	}
	if suspended && got == (condResult{http.StatusPreconditionFailed, "PreconditionFailed"}) && (want.Code == http.StatusOK || want.Code == http.StatusNotFound) {
		return true, nil
	}
	return false, fmt.Errorf("status %d %q, want %d %q", got.Code, got.ErrCode, want.Code, want.ErrCode)
}

func condSequence(t *testing.T, c condCase, write condWriter, path string, initial []byte, suspended bool, observe func(string)) condObject {
	t.Helper()
	current := c.get(t, path)
	if !bytes.Equal(current.Data, initial) {
		t.Fatalf("condition not established: %s does not hold its initial bytes", path)
	}
	step := func(name string, data []byte, header, value string, wantCode int, wantErr string) {
		t.Helper()
		r := write(t, path, data, header, value)
		after := c.get(t, path)
		t.Logf("RGW_COND step=%s %s=%q status=%d code=%s etag=%s version=%q present=%t", name, header, value, r.Code, r.ErrCode, after.ETag, after.VersionID, after.Data != nil)
		symptom, err := judgeWrite(suspended, r, condResult{wantCode, wantErr}, current, after, data)
		if err != nil {
			t.Fatalf("%s %s: %v", path, name, err)
		}
		if symptom {
			observe(fmt.Sprintf("%s %s: 412 instead of %d", path, name, wantCode))
		}
		current = after
	}
	const precondition = "PreconditionFailed"
	step("existing-if-none-match", []byte("refused duplicate"), "If-None-Match", "*", http.StatusPreconditionFailed, precondition)
	step("existing-if-match", []byte(path+" v2"), "If-Match", current.ETag, http.StatusOK, "")
	step("wrong-if-match", []byte("refused wrong etag"), "If-Match", condWrongETag, http.StatusPreconditionFailed, precondition)

	lastTag := current.ETag
	deleted := c.signed(t, http.MethodDelete, path, nil, nil)
	harness.RGWBackendRequire(t, deleted, http.StatusNoContent)
	marker := deleted.Headers.Get("X-Amz-Delete-Marker")
	t.Logf("RGW_COND step=delete status=%d delete_marker=%q version=%q", deleted.Code, marker, deleted.Headers.Get("X-Amz-Version-Id"))
	if suspended && (marker != "true" || deleted.Headers.Get("X-Amz-Version-Id") != "null") {
		t.Fatalf("condition not established: DELETE on the suspended bucket did not write a null delete marker")
	}
	if current = c.get(t, path); current.Data != nil {
		t.Fatal("the deleted key still has a current version")
	}

	step("deleted-if-match", []byte("refused missing key"), "If-Match", lastTag, http.StatusNotFound, "NoSuchKey")
	step("deleted-if-none-match", []byte(path+" v3"), "If-None-Match", "*", http.StatusOK, "")
	if current.Data == nil {
		t.Logf("RGW_COND steps duplicate-if-none-match and subsequent-if-match not reached: the key has no current version")
		return current
	}
	step("duplicate-if-none-match", []byte("refused second create"), "If-None-Match", "*", http.StatusPreconditionFailed, precondition)
	step("subsequent-if-match", []byte(path+" v4"), "If-Match", current.ETag, http.StatusOK, "")
	return current
}

// condFreshKey checks that this writer can create a fresh key once and
// rejects a duplicate conditional create. A failed control prevents a verdict.
func condFreshKey(t *testing.T, c condCase, write condWriter, path string) {
	t.Helper()
	created := write(t, path, []byte("fresh"), "If-None-Match", "*")
	first := c.get(t, path)
	duplicate := write(t, path, []byte("fresh duplicate"), "If-None-Match", "*")
	t.Logf("RGW_COND control=%s create=%d duplicate=%d %s", path, created.Code, duplicate.Code, duplicate.ErrCode)
	_, err := judgeWrite(false, duplicate, condResult{http.StatusPreconditionFailed, "PreconditionFailed"}, first, c.get(t, path), []byte("fresh duplicate"))
	if created != (condResult{http.StatusOK, ""}) || !bytes.Equal(first.Data, []byte("fresh")) || err != nil {
		t.Fatalf("control not established: create-once on %s answered %d then %d (%v)", path, created.Code, duplicate.Code, err)
	}
}

func TestRGWSuspendedConditionalWrites(t *testing.T) {
	image := experiment.Image(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
	defer cancel()
	cluster, _ := harness.NewSingleImageCluster(t, ceph.Run, image, ceph.WithClusterConfig(ceph.ClusterConfig{}.WithOSDCount(1)))
	const control, suspended = "/tc-cond-never-versioned", "/tc-cond-suspended"
	_, client := harness.RGWVersionBuckets(t, ctx, cluster, control, suspended)
	c := condCase{ctx: ctx, client: client}
	writers := []struct {
		name  string
		write condWriter
	}{{"put", c.put}, {"multipart", c.multipart}}

	t.Run("never-versioned", func(t *testing.T) {
		const bucket = control

		for _, w := range writers {
			t.Run(w.name, func(t *testing.T) {
				path := bucket + "/" + w.name
				initial := []byte(path + " v1")
				harness.RGWBackendRequire(t, c.signed(t, http.MethodPut, path, initial, nil), http.StatusOK)
				condFreshKey(t, c, w.write, bucket+"/fresh-"+w.name)
				condSequence(t, c, w.write, path, initial, false, nil)
				c.requireNoPendingUploads(t, bucket)
			})
		}
	})

	if t.Failed() {
		return
	}
	var symptoms []string
	t.Run("suspended", func(t *testing.T) {
		const bucket = suspended

		harness.RGWSetVersioning(t, ctx, client, bucket, "Enabled")
		firstIDs := map[string]string{}
		for _, w := range writers {
			path := bucket + "/" + w.name
			r := c.signed(t, http.MethodPut, path, []byte(path+" v1"), nil)
			harness.RGWBackendRequire(t, r, http.StatusOK)
			if firstIDs[w.name] = r.Headers.Get("X-Amz-Version-Id"); firstIDs[w.name] == "" || firstIDs[w.name] == "null" {
				t.Fatalf("condition not established: %s written while versioning was enabled has version %q", path, firstIDs[w.name])
			}
		}
		harness.RGWSetVersioning(t, ctx, client, bucket, "Suspended")
		for _, w := range writers {
			t.Run(w.name, func(t *testing.T) {
				path := bucket + "/" + w.name
				versions, markers := c.versions(t, bucket, w.name)
				if len(versions) != 1 || len(markers) != 0 || versions[0].Key != w.name || versions[0].VersionID != firstIDs[w.name] || !versions[0].IsLatest {
					t.Fatalf("condition not established: %s is not a single latest version %q", path, firstIDs[w.name])
				}
				initialTag := versions[0].ETag
				condFreshKey(t, c, w.write, bucket+"/fresh-"+w.name)
				final := condSequence(t, c, w.write, path, []byte(path+" v1"), true, func(symptom string) { symptoms = append(symptoms, symptom) })

				// The version written while versioning was enabled survives
				// every step, and the null entry is the one the GET reads.
				versions, markers = c.versions(t, bucket, w.name)
				var kept, null []condVersion
				for _, v := range versions {
					if v.Key != w.name {
						t.Fatalf("unexpected key %q", v.Key)
					}
					if v.VersionID == firstIDs[w.name] {
						kept = append(kept, v)
					} else {
						null = append(null, v)
					}
				}
				if len(kept) != 1 || kept[0].IsLatest || kept[0].ETag != initialTag {
					t.Errorf("version %q of %s: %+v, want it kept and not latest", firstIDs[w.name], path, kept)
				}
				switch {
				case final.Data != nil && (len(null) != 1 || len(markers) != 0 || null[0].VersionID != "null" || !null[0].IsLatest || null[0].ETag != final.ETag):
					t.Errorf("%s: listing %+v %+v, want one latest null version with ETag %s", path, null, markers, final.ETag)
				case final.Data == nil && (len(null) != 0 || len(markers) != 1 || markers[0].Key != w.name || markers[0].VersionID != "null" || !markers[0].IsLatest):
					t.Errorf("%s: listing %+v %+v, want one latest null delete marker", path, null, markers)
				}
				c.requireNoPendingUploads(t, bucket)
			})
		}
	})
	if t.Failed() {
		return
	}
	experiment.Report(t, "rgw_suspended_conditional_writes", image, symptoms)
}
