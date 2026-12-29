package empty_sse_header_test

import (
	"bytes"
	"context"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	sseHeader = "X-Amz-Server-Side-Encryption"

	bucket    = "/tc-sse-empty"
	versioned = "/tc-sse-empty-versioned"
)

// TestRGWEmptySSEHeader reports whether RGW accepts a PUT whose
// x-amz-server-side-encryption header is present with an empty value, instead
// of refusing it as it refuses an invalid algorithm.
func TestRGWEmptySSEHeader(t *testing.T) {
	// Given a gateway with two buckets without default encryption, one of them
	// with a version of an object, and a client that sends and signs an empty
	// header. The gateway refuses an invalid algorithm and stores an object
	// without the header unencrypted.
	lab := harness.Start(t)
	c := newSSECase(t, lab)
	requireWireHeader(t, lab.S3)
	c.requireInvalidRefused(t, bucket+"/invalid")
	c.requireOmittedStored(t, bucket+"/omitted")
	seed := c.seedVersion(t, versioned+"/key")

	// When the header is sent empty for a new key and over the version.
	created := c.putNewKey(t, bucket+"/empty", sseHeaders(""))
	replaced := c.putOver(t, seed, sseHeaders(""))

	// Then an affected version stores both without encryption, and a fixed one
	// refuses both with InvalidArgument and changes nothing.
	lab.Report(judge(created, replaced))
}

// newSSECase creates the buckets and requires that neither has a default
// encryption.
func newSSECase(t *testing.T, lab *harness.Lab) *sseCase {
	t.Helper()
	c := &sseCase{ctx: lab.Ctx, client: lab.S3, objects: map[string]bool{}}
	var created []string
	t.Cleanup(func() { c.cleanup(t, created) })
	for _, path := range []string{bucket, versioned} {
		harness.S3Require(t, c.signed(t, lab.Ctx, http.MethodPut, path, nil, nil), http.StatusOK)
		created = append(created, path)
	}
	c.requireNoDefaultEncryption(t, bucket)
	c.requireNoDefaultEncryption(t, versioned)
	harness.RGWSetVersioning(t, lab.Ctx, lab.S3, versioned, "Enabled")
	return c
}

// requireInvalidRefused is the control that establishes how RGW refuses an
// algorithm that it does not know.
func (c *sseCase) requireInvalidRefused(t *testing.T, path string) {
	t.Helper()
	invalid := c.put(t, path, []byte("invalid algorithm"), sseHeaders("AES-INVALID"))
	if invalid.Code != http.StatusBadRequest || invalid.Failure.Code != "InvalidArgument" || invalid.Failure.Message == "" {
		t.Fatalf("control not established: invalid algorithm answered %d %s %q", invalid.Code, invalid.Failure.Code, invalid.Failure.Message)
	}
	if c.get(t, path).Data != nil {
		t.Fatal("control not established: the refused invalid-algorithm PUT created an object")
	}
}

// requireOmittedStored is the control that writes without the header.
func (c *sseCase) requireOmittedStored(t *testing.T, path string) {
	t.Helper()
	data := []byte("header omitted")
	if r := c.put(t, path, data, nil); r.Code != http.StatusOK || r.Encryption != "" {
		t.Fatalf("PUT without the header: status %d, response encryption %q", r.Code, r.Encryption)
	}
	if got := c.get(t, path); !bytes.Equal(got.Data, data) || got.Encryption != "" {
		t.Fatalf("GET of the object written without the header: %d bytes, encryption %q", len(got.Data), got.Encryption)
	}
}

// seededVersion is the only version of an object before the trigger.
type seededVersion struct {
	path   string
	object sseObject
}

func (c *sseCase) seedVersion(t *testing.T, path string) seededVersion {
	t.Helper()
	data := []byte("seed bytes")
	r := c.put(t, path, data, nil)
	if r.Code != http.StatusOK || r.VersionID == "" || r.VersionID == "null" {
		t.Fatalf("condition not established: seed PUT answered %d with version %q", r.Code, r.VersionID)
	}
	object := c.get(t, path)
	if !bytes.Equal(object.Data, data) || object.VersionID != r.VersionID {
		t.Fatalf("condition not established: the seed reads back %d bytes of version %q, want version %q", len(object.Data), object.VersionID, r.VersionID)
	}
	return seededVersion{path, object}
}

// putNewKey sends a PUT for a key without an object and reads the key.
func (c *sseCase) putNewKey(t *testing.T, path string, headers http.Header) emptyPUT {
	t.Helper()
	data := []byte("header present and empty")
	r := c.put(t, path, data, headers)
	got := c.get(t, path)
	return emptyPUT{Name: "new key", Answer: r,
		Unchanged: got.Data == nil,
		Stored:    bytes.Equal(got.Data, data) && got.Encryption == ""}
}

// putOver sends a PUT for the key of seed and reads the key and its versions.
func (c *sseCase) putOver(t *testing.T, seed seededVersion, headers http.Header) emptyPUT {
	t.Helper()
	data := []byte("replacement from an empty header")
	r := c.put(t, seed.path, data, headers)
	got := c.get(t, seed.path)
	list, markers := c.versions(t, versioned, "key")
	has := func(id string, latest bool) bool {
		return slices.ContainsFunc(list, func(v sseVersion) bool { return v.VersionID == id && v.IsLatest == latest })
	}
	old := seed.object
	return emptyPUT{Name: "overwrite", Answer: r,
		Unchanged: bytes.Equal(got.Data, old.Data) && got.ETag == old.ETag && got.VersionID == old.VersionID &&
			len(list) == 1 && len(markers) == 0 && list[0].VersionID == old.VersionID,
		Stored: bytes.Equal(got.Data, data) && got.Encryption == "" &&
			r.VersionID != "" && r.VersionID != "null" && r.VersionID != old.VersionID && got.VersionID == r.VersionID &&
			len(list) == 2 && len(markers) == 0 && has(r.VersionID, true) && has(old.VersionID, false)}
}

// sseCase sends the requests of the experiment and owns what they create.
type sseCase struct {
	ctx    context.Context
	client harness.S3Client
	// objects records every key that a request may have created, accepted
	// or not, so the cleanup deletes exactly what the test owns.
	objects map[string]bool
}

func (c *sseCase) signed(t *testing.T, ctx context.Context, method, path string, payload []byte, headers http.Header) harness.S3Response {
	t.Helper()
	return harness.S3Do(t, ctx, c.client, "s3", method, path, payload, headers)
}

// sseHeaders returns headers with the SSE algorithm header present with
// value, which may be empty.
func sseHeaders(value string) http.Header {
	return http.Header{sseHeader: {value}}
}

func (c *sseCase) put(t *testing.T, path string, data []byte, headers http.Header) sseResult {
	t.Helper()
	c.objects[path] = true
	r := c.signed(t, c.ctx, http.MethodPut, path, data, headers)
	result := sseResult{Code: r.Code, Encryption: r.Headers.Get(sseHeader), VersionID: r.Headers.Get("X-Amz-Version-Id")}
	if r.Code != http.StatusOK {
		if err := xml.Unmarshal(r.Body, &result.Failure); err != nil {
			t.Fatalf("PUT %s: status=%d invalid S3 error document: %v", path, r.Code, err)
		}
	}
	sent, present := headers[sseHeader]
	t.Logf("RGW_SSE put=%s header-present=%t header=%q status=%d code=%s message=%q response-sse=%q version=%q",
		path, present, strings.Join(sent, ","), r.Code, result.Failure.Code, result.Failure.Message, result.Encryption, result.VersionID)
	return result
}

// sseObject is a stored object. Data is nil if there is none.
type sseObject struct {
	Data       []byte
	ETag       string
	Encryption string
	VersionID  string
}

// get reads path with a fresh request.
func (c *sseCase) get(t *testing.T, path string) sseObject {
	t.Helper()
	r := c.signed(t, c.ctx, http.MethodGet, path, nil, nil)
	switch {
	case r.Code == http.StatusOK:
		return sseObject{Data: r.Body, ETag: r.Headers.Get("ETag"), Encryption: r.Headers.Get(sseHeader), VersionID: r.Headers.Get("X-Amz-Version-Id")}
	case r.Code == http.StatusNotFound && harness.S3ErrorCode(r.Body) == "NoSuchKey":
		return sseObject{}
	default:
		t.Fatalf("fresh GET %s: status=%d code=%s", path, r.Code, harness.S3ErrorCode(r.Body))
		return sseObject{}
	}
}

type sseVersion struct {
	Key       string `xml:"Key"`
	VersionID string `xml:"VersionId"`
	ETag      string `xml:"ETag"`
	IsLatest  bool   `xml:"IsLatest"`
}

// versions lists every version and delete marker under prefix.
func (c *sseCase) versions(t *testing.T, bucket, prefix string) (versions, markers []sseVersion) {
	t.Helper()
	r := c.signed(t, c.ctx, http.MethodGet, bucket+"?versions&prefix="+url.QueryEscape(prefix), nil, nil)
	harness.S3Require(t, r, http.StatusOK)
	var listing struct {
		IsTruncated bool         `xml:"IsTruncated"`
		Versions    []sseVersion `xml:"Version"`
		Markers     []sseVersion `xml:"DeleteMarker"`
	}
	if err := xml.Unmarshal(r.Body, &listing); err != nil || listing.IsTruncated {
		t.Fatalf("version listing of %s/%s: truncated=%t %v", bucket, prefix, listing.IsTruncated, err)
	}
	t.Logf("RGW_SSE versions bucket=%s prefix=%s versions=%+v markers=%+v", bucket, prefix, listing.Versions, listing.Markers)
	return listing.Versions, listing.Markers
}

// requireNoDefaultEncryption requires that bucket has no default
// encryption, so no implicit default can explain a result.
func (c *sseCase) requireNoDefaultEncryption(t *testing.T, bucket string) {
	t.Helper()
	r := c.signed(t, c.ctx, http.MethodGet, bucket+"?encryption", nil, nil)
	code := harness.S3ErrorCode(r.Body)
	t.Logf("RGW_SSE bucket=%s get-encryption status=%d code=%s", bucket, r.Code, code)
	if r.Code != http.StatusNotFound || code != "ServerSideEncryptionConfigurationNotFoundError" {
		t.Fatalf("condition not established: bucket %s has a default encryption configuration (status %d %s)", bucket, r.Code, code)
	}
}

// cleanup deletes the versions the test owns in each bucket of buckets, the
// ones the test created, and then the bucket.
func (c *sseCase) cleanup(t *testing.T, buckets []string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	failed := false
	for _, bucket := range buckets {
		r := c.signed(t, ctx, http.MethodGet, bucket+"?versions", nil, nil)
		var listing struct {
			Versions []sseVersion `xml:"Version"`
			Markers  []sseVersion `xml:"DeleteMarker"`
		}
		if r.Code != http.StatusOK || xml.Unmarshal(r.Body, &listing) != nil {
			t.Errorf("RGW_SSE cleanup failed: list %s: %d", bucket, r.Code)
			failed = true
			continue
		}
		for _, v := range append(listing.Versions, listing.Markers...) {
			if !c.objects[bucket+"/"+v.Key] {
				t.Errorf("RGW_SSE cleanup: %s/%s is not owned by the test; left in place", bucket, v.Key)
				failed = true
				continue
			}
			if d := c.signed(t, ctx, http.MethodDelete, bucket+"/"+v.Key+"?versionId="+url.QueryEscape(v.VersionID), nil, nil); d.Code != http.StatusNoContent {
				t.Errorf("RGW_SSE cleanup failed: delete %s/%s version %s: %d", bucket, v.Key, v.VersionID, d.Code)
				failed = true
			}
		}
		if d := c.signed(t, ctx, http.MethodDelete, bucket, nil, nil); d.Code != http.StatusNoContent {
			t.Errorf("RGW_SSE cleanup failed: delete bucket %s: %d %s", bucket, d.Code, harness.S3ErrorCode(d.Body))
			failed = true
		}
	}
	t.Logf("RGW_SSE cleanup buckets=%d objects=%d failed=%t", len(buckets), len(c.objects), failed)
}

// requireWireHeader sends the empty-header PUT through the same signer and
// transport to a local listener and requires that the request carries the
// header with an empty value and signs it. A client that drops empty headers
// would make the native result say nothing about the empty value.
func requireWireHeader(t *testing.T, client harness.S3Client) {
	t.Helper()
	type seen struct {
		present bool
		value   string
		signed  string
	}
	got := make(chan seen, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		values, present := r.Header[sseHeader]
		got <- seen{present: present, value: strings.Join(values, ","), signed: r.Header.Get("Authorization")}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	local := client
	local.Endpoint = server.URL
	harness.S3Do(t, t.Context(), local, "s3", http.MethodPut, "/wire/empty", []byte("wire"), sseHeaders(""))
	s := <-got
	_, signedHeaders, _ := strings.Cut(s.signed, "SignedHeaders=")
	signedHeaders, _, _ = strings.Cut(signedHeaders, ",")
	signed := slices.Contains(strings.Split(signedHeaders, ";"), "x-amz-server-side-encryption")
	t.Logf("RGW_SSE wire header-present=%t value=%q signed=%t", s.present, s.value, signed)
	if !s.present || s.value != "" || !signed {
		t.Fatalf("condition not established: the client did not send and sign an empty %s header", sseHeader)
	}
}
