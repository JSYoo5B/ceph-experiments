package slo_head_segment_reads_test

import (
	"bytes"
	cryptorand "crypto/rand"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
)

const (
	// sloDataPool is the data pool of the default zone's default placement.
	sloDataPool = "default.rgw.buckets.data"
	sloUser     = "tc-slo"
	// Every layout carries the same payload: three segments, or two parts,
	// of the sizes below.
	sloSegmentSize = 3 << 20
	sloSegments    = 3
	sloPayloadSize = sloSegments * sloSegmentSize
	sloFirstPart   = 5 << 20
	// The history size and duration the case gives the OSD, so the history
	// keeps every operation of the test.
	sloHistorySize     = 20000
	sloHistoryDuration = 3600
)

// The buckets of the case, one per layout, so each layout's objects have
// their own prefix in the data pool.
const (
	sloBucket         = "tc-slo"
	sloSegmentBucket  = "tc-slo-segments"
	dloBucket         = "tc-dlo"
	dloSegmentBucket  = "tc-dlo-segments"
	s3Bucket          = "tc-s3"
	sloObject         = "slo"
	dloObject         = "dlo"
	singleObject      = "single"
	multipartObject   = "multipart"
	segmentNamePrefix = "segment-"
)

const (
	sloPath       = "/" + sloBucket + "/" + sloObject
	dloPath       = "/" + dloBucket + "/" + dloObject
	singlePath    = "/" + s3Bucket + "/" + singleObject
	multipartPath = "/" + s3Bucket + "/" + multipartObject
)

// TestRGWSLOHeadSegmentReads reports whether a plain HEAD of a Swift Static
// Large Object makes the gateway read the payload of every segment from
// RADOS.
func TestRGWSLOHeadSegmentReads(t *testing.T) {
	// Given a static large object of three segments, the same payload in three
	// other layouts, and an OSD whose history shows every operation on them. A
	// HEAD of the other layouts reads no data, and a full GET of the static
	// large object reads every segment.
	lab := harness.Start(t)
	c := newSLOCase(t, lab)
	payload := c.storeLayouts(t)
	stored := c.locateObjects(t)
	osd := newObserver(t, lab)
	c.requireMetadataHeads(t, osd, stored)
	get := osd.window(t, "get-static-large-object", func() { requireGet(t, c.swift(t, http.MethodGet, sloPath, nil, nil), payload) })
	osd.requireIdle(t, "idle-between")

	// When the static large object gets one plain HEAD.
	head := osd.window(t, "head-static-large-object", func() { requireHead(t, c.swift(t, http.MethodHead, sloPath, nil, nil)) })
	osd.requireIdle(t, "idle-after")

	// Then an affected gateway reads all bytes of every segment for the HEAD as
	// it does for the GET, and a fixed one reads none.
	lab.Report(judgeSLOHead(stored.manifest, stored.segments, get, head))
}

// sloCase is the gateway under test with its two clients, which act for the
// same user: the Swift storage URL and token, and the S3 signer.
type sloCase struct {
	lab     *harness.Lab
	storage string
	token   string
	s3      harness.S3Client
}

// newSLOCase creates one user with an S3 key and a Swift subuser and logs in.
func newSLOCase(t *testing.T, lab *harness.Lab) *sloCase {
	t.Helper()
	user, err := lab.Gateway.CreateUser(lab.Ctx, rgw.UserConfig{ID: sloUser, DisplayName: "static large object case"})
	if err != nil {
		t.Fatal(err)
	}
	c := &sloCase{lab: lab, s3: lab.S3}
	c.s3.HTTP.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c.s3.AccessKey, c.s3.SecretKey, err = user.CreationKey().Credentials()
	if err != nil {
		t.Fatal(err)
	}
	swiftKey := cryptorand.Text()
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "subuser", "create", "--uid", sloUser, "--subuser", sloUser+":swift", "--access", "full", "--key-type", "swift", "--secret-key", swiftKey)
	login, err := http.NewRequestWithContext(lab.Ctx, http.MethodGet, c.s3.Endpoint+"/auth/1.0", nil)
	if err != nil {
		t.Fatal(err)
	}
	login.Header.Set("X-Auth-User", sloUser+":swift")
	login.Header.Set("X-Auth-Key", swiftKey)
	auth := harness.HTTPDo(t, c.s3.HTTP, login)
	storage, err := url.Parse(auth.Headers.Get("X-Storage-Url"))
	c.token = auth.Headers.Get("X-Auth-Token")
	if auth.Code/100 != 2 || err != nil || storage.Path == "" || c.token == "" {
		t.Fatalf("condition not established: Swift authentication answered %d without a storage URL or a token (%v)", auth.Code, err)
	}
	c.storage = c.s3.Endpoint + strings.TrimSuffix(storage.Path, "/")
	return c
}

// swift sends one Swift request for path below the storage URL.
func (c *sloCase) swift(t *testing.T, method, path string, payload []byte, headers http.Header) harness.S3Response {
	t.Helper()
	request, err := http.NewRequestWithContext(c.lab.Ctx, method, c.storage+path, bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	for key, values := range headers {
		request.Header[key] = slices.Clone(values)
	}
	request.Header.Set("X-Auth-Token", c.token)
	return harness.HTTPDo(t, c.s3.HTTP, request)
}

func (c *sloCase) signed(t *testing.T, method, path string, payload []byte) harness.S3Response {
	t.Helper()
	return harness.S3Do(t, c.lab.Ctx, c.s3, "s3", method, path, payload, nil)
}

func segmentName(i int) string { return fmt.Sprintf("%s%04d", segmentNamePrefix, i) }

// storeLayouts stores one payload in the four layouts and requires that each
// reads back whole and that the large objects are what they are meant to be.
func (c *sloCase) storeLayouts(t *testing.T) []byte {
	t.Helper()
	payload := make([]byte, sloPayloadSize)
	if _, err := rand.NewChaCha8([32]byte{1}).Read(payload); err != nil {
		t.Fatal(err)
	}
	for _, bucket := range []string{sloBucket, sloSegmentBucket, dloBucket, dloSegmentBucket, s3Bucket} {
		harness.S3Require(t, c.swift(t, http.MethodPut, "/"+bucket, nil, nil), http.StatusCreated)
	}
	type manifestEntry struct {
		Path string `json:"path"`
		ETag string `json:"etag"`
		Size int    `json:"size_bytes"`
	}
	var manifest []manifestEntry
	for i := range sloSegments {
		data := payload[i*sloSegmentSize : (i+1)*sloSegmentSize]
		for _, bucket := range []string{sloSegmentBucket, dloSegmentBucket} {
			path := "/" + bucket + "/" + segmentName(i)
			stored := c.swift(t, http.MethodPut, path, data, nil)
			harness.S3Require(t, stored, http.StatusCreated)
			if bucket == sloSegmentBucket {
				manifest = append(manifest, manifestEntry{Path: path, ETag: strings.Trim(stored.Headers.Get("ETag"), `"`), Size: len(data)})
			}
		}
	}
	document, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	const dloManifest = dloSegmentBucket + "/" + segmentNamePrefix
	harness.S3Require(t, c.swift(t, http.MethodPut, sloPath+"?multipart-manifest=put", document, nil), http.StatusCreated)
	harness.S3Require(t, c.swift(t, http.MethodPut, dloPath, nil, http.Header{"X-Object-Manifest": {dloManifest}}), http.StatusCreated)
	harness.S3Require(t, c.signed(t, http.MethodPut, singlePath, payload), http.StatusOK)
	harness.S3Multipart(t, c.lab.Ctx, c.s3, multipartPath, nil, payload[:sloFirstPart], payload[sloFirstPart:])

	for _, path := range []string{sloPath, dloPath} {
		requireGet(t, c.swift(t, http.MethodGet, path, nil, nil), payload)
	}
	for _, path := range []string{singlePath, multipartPath} {
		requireGet(t, c.signed(t, http.MethodGet, path, nil), payload)
	}
	if got := c.swift(t, http.MethodHead, sloPath, nil, nil).Headers.Get("X-Static-Large-Object"); !strings.EqualFold(got, "true") {
		t.Fatalf("condition not established: %s is not a static large object (X-Static-Large-Object %q)", sloPath, got)
	}
	if got := c.swift(t, http.MethodHead, dloPath, nil, nil).Headers.Get("X-Object-Manifest"); got != dloManifest {
		t.Fatalf("condition not established: %s is not a dynamic large object over %s (X-Object-Manifest %q)", dloPath, dloManifest, got)
	}
	return payload
}

// storedObjects are the objects of the layouts in the data pool: the manifest
// and the segments of the static large object, and the head objects of the
// controls.
type storedObjects struct {
	manifest               string
	segments               []segment
	single, multipart, dlo string
}

// locateObjects requires that the data pool has every object of the layouts
// under the marker of its bucket.
func (c *sloCase) locateObjects(t *testing.T) storedObjects {
	t.Helper()
	sloSegmentMarker, dloSegmentMarker, s3Marker := c.marker(t, sloSegmentBucket), c.marker(t, dloSegmentBucket), c.marker(t, s3Bucket)
	stored := storedObjects{
		manifest: c.marker(t, sloBucket) + sloObject,
		single:   s3Marker + singleObject, multipart: s3Marker + multipartObject,
		dlo: c.marker(t, dloBucket) + dloObject,
	}
	expected := []string{stored.manifest, stored.dlo, stored.single, stored.multipart}
	for i := range sloSegments {
		object := sloSegmentMarker + segmentName(i)
		stored.segments = append(stored.segments, segment{Object: object, Size: sloSegmentSize})
		expected = append(expected, object, dloSegmentMarker+segmentName(i))
	}
	listed := strings.Fields(c.lab.Exec("timeout", "60", "rados", "-p", sloDataPool, "ls"))
	for _, object := range expected {
		if !slices.Contains(listed, object) {
			t.Fatalf("condition not established: the data pool has no object %s: %v", object, listed)
		}
	}
	return stored
}

// requireMetadataHeads is the control of the HEADs that read no data, each
// through the protocol that created the object.
func (c *sloCase) requireMetadataHeads(t *testing.T, osd *observer, stored storedObjects) {
	t.Helper()
	for _, control := range []struct {
		name, head string
		request    func() harness.S3Response
	}{
		{"head-single-put", stored.single, func() harness.S3Response { return c.signed(t, http.MethodHead, singlePath, nil) }},
		{"head-multipart", stored.multipart, func() harness.S3Response { return c.signed(t, http.MethodHead, multipartPath, nil) }},
		{"head-dynamic-large-object", stored.dlo, func() harness.S3Response { return c.swift(t, http.MethodHead, dloPath, nil, nil) }},
	} {
		got := osd.window(t, control.name, func() { requireHead(t, control.request()) })
		if err := requireMetadataOnly(got.Ops, control.head); err != nil {
			t.Fatalf("%s: %v", control.name, err)
		}
	}
}

// observer reads what the only OSD did between two moments: its history of
// client operations and its counter of bytes returned for reads.
type observer struct {
	lab  *harness.Lab
	osd  *ceph.OSDContainer
	pool int64
	// seen are the operations of the windows before, of which there were
	// windows.
	seen    map[string]bool
	windows int
}

// newObserver makes the OSD keep every operation of the test. With the op
// tracker's messages gathered, the OSD describes an operation when it receives
// it, so the history names the method of a class call and the extent a read
// asks for. It returns after a window without a request stayed empty.
func newObserver(t *testing.T, lab *harness.Lab) *observer {
	t.Helper()
	pool, err := lab.Cluster.Pool(lab.Ctx, sloDataPool)
	if err != nil {
		t.Fatal(err)
	}
	state, err := pool.Status(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(osds) != 1 {
		t.Fatalf("want one OSD, got %d", len(osds))
	}
	o := &observer{lab: lab, osd: osds[0], pool: state.ID, seen: map[string]bool{}}
	for option, value := range map[string]string{"osd_op_history_size": strconv.Itoa(sloHistorySize), "osd_op_history_duration": strconv.Itoa(sloHistoryDuration), "debug_optracker": "0/6"} {
		if out, err := o.osd.AdminSocket(lab.Ctx, "config", "set", option, value); err != nil {
			t.Fatalf("set %s: %v: %s", option, err, out)
		}
	}
	o.window(t, "baseline", nil)
	o.requireIdle(t, "idle-before")
	return o
}

func (o *observer) history(t *testing.T) opHistory {
	t.Helper()
	report, err := o.osd.AdminSocket(o.lab.Ctx, "dump_historic_ops")
	if err != nil {
		t.Fatal(err)
	}
	got, err := parseOpHistory(report)
	if err != nil {
		t.Fatal(err)
	}
	if got.Size != sloHistorySize {
		t.Fatalf("condition not established: the op history keeps %d entries, want %d", got.Size, sloHistorySize)
	}
	return got
}

func (o *observer) outBytes(t *testing.T) int64 {
	t.Helper()
	report, err := o.osd.AdminSocket(o.lab.Ctx, "perf", "dump", "osd")
	if err != nil {
		t.Fatal(err)
	}
	got, err := parseReadOutBytes(report)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// window sends request, if any, and returns what the OSD recorded since the
// window before it. It closes the window with an operation of its own on a new
// object of the data pool, sent after the response, and waits until the history
// holds it.
func (o *observer) window(t *testing.T, name string, request func()) sloWindow {
	t.Helper()
	o.windows++
	marker := fmt.Sprintf("tc-slo-window-%d", o.windows)
	before := o.outBytes(t)
	if request != nil {
		request()
	}
	o.lab.Exec("timeout", "60", "rados", "-p", sloDataPool, "create", marker)
	closed := func(op osdOp) bool { return op.Pool == o.pool && op.Object == marker }
	got := o.history(t)
	for deadline := time.Now().Add(time.Minute); !slices.ContainsFunc(got.Ops, closed); got = o.history(t) {
		if time.Now().After(deadline) {
			t.Fatalf("window %s not observed: the op history does not hold the operation on %s", name, marker)
		}
		time.Sleep(200 * time.Millisecond)
	}
	for _, op := range got.Ops {
		if o.windows > 1 && !o.seen[op.ReqID] && op.Pool == o.pool && op.Object != marker {
			t.Logf("RGW_SLO_HEAD window=%s object=%s operation=%q", name, op.Object, op.Subs)
		}
	}
	ops, err := windowOps(got, o.seen, o.pool, marker)
	if err != nil {
		t.Fatalf("window %s: %v", name, err)
	}
	returned, err := readOutDelta(before, o.outBytes(t))
	if err != nil {
		t.Fatalf("window %s: %v", name, err)
	}
	t.Logf("RGW_SLO_HEAD window=%s out-bytes=%d ops=%+v", name, returned, ops)
	return sloWindow{Ops: ops, OutBytes: returned}
}

// requireIdle requires a window without a request to be empty, so that nothing
// else uses the data pool and no operation arrives late.
func (o *observer) requireIdle(t *testing.T, name string) {
	t.Helper()
	if got := o.window(t, name, nil); len(got.Ops) != 0 {
		t.Fatalf("control not established: the window %s without a request recorded operations in the data pool: %+v", name, got.Ops)
	}
}

// marker returns the prefix of the objects of bucket in the data pool.
func (c *sloCase) marker(t *testing.T, bucket string) string {
	t.Helper()
	marker, err := parseBucketMarker(harness.RGWAdmin(t, c.lab.Ctx, c.lab.Gateway, "bucket", "stats", "--bucket", bucket))
	if err != nil {
		t.Fatalf("bucket %s: %v", bucket, err)
	}
	return marker + "_"
}

// requireHead requires the answer of a plain HEAD: 200, the payload's length
// and no body.
func requireHead(t *testing.T, r harness.S3Response) {
	t.Helper()
	if length := r.Headers.Get("Content-Length"); r.Code != http.StatusOK || length != strconv.Itoa(sloPayloadSize) || len(r.Body) != 0 {
		t.Fatalf("condition not established: %s answered %d with Content-Length %q and %d body bytes, want 200, %d and none", r.Operation, r.Code, length, len(r.Body), sloPayloadSize)
	}
}

// requireGet requires the answer of a full GET: 200 and exactly payload.
func requireGet(t *testing.T, r harness.S3Response, payload []byte) {
	t.Helper()
	if r.Code != http.StatusOK || !bytes.Equal(r.Body, payload) {
		t.Fatalf("condition not established: %s answered %d with %d bytes, want 200 and the %d bytes of the payload", r.Operation, r.Code, len(r.Body), len(payload))
	}
}
