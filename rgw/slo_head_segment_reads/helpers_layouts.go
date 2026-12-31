package slo_head_segment_reads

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

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
)

// dataPool is the data pool of the default placement in the default zone.
const dataPool = "default.rgw.buckets.data"

func newPayload(size int) []byte {
	payload := make([]byte, size)
	_, _ = rand.NewChaCha8([32]byte{1}).Read(payload) // It returns no error.
	return payload
}

// client acts for one user with both protocols: with S3, and with the storage URL and the token
// of Swift.
type client struct {
	s3             harness.S3Client
	storage, token string
}

// newClient creates a user with an S3 key and a Swift subuser and logs in.
func newClient(lab *harness.Lab) client {
	lab.T.Helper()
	const name = "tc-slo"
	user, err := lab.Gateway.CreateUser(lab.Ctx, rgw.UserConfig{ID: name, DisplayName: "static large object case"})
	if err != nil {
		lab.T.Fatal(err)
	}
	c := client{s3: lab.S3}
	c.s3.HTTP.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c.s3.AccessKey, c.s3.SecretKey, err = user.CreationKey().Credentials()
	if err != nil {
		lab.T.Fatal(err)
	}
	swiftKey := cryptorand.Text()
	harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "subuser", "create", "--uid", name, "--subuser", name+":swift", "--access", "full", "--key-type", "swift", "--secret-key", swiftKey)
	login, err := http.NewRequestWithContext(lab.Ctx, http.MethodGet, c.s3.Endpoint+"/auth/1.0", nil)
	if err != nil {
		lab.T.Fatal(err)
	}
	login.Header.Set("X-Auth-User", name+":swift")
	login.Header.Set("X-Auth-Key", swiftKey)
	auth := harness.HTTPDo(lab.T, c.s3.HTTP, login)
	storage, err := url.Parse(auth.Headers.Get("X-Storage-Url"))
	c.token = auth.Headers.Get("X-Auth-Token")
	if auth.Code/100 != 2 || err != nil || storage.Path == "" || c.token == "" {
		lab.T.Fatalf("condition not established: Swift authentication answered %d without a storage URL or a token (%v)", auth.Code, err)
	}
	c.storage = c.s3.Endpoint + strings.TrimSuffix(storage.Path, "/")
	return c
}

// swift sends a Swift request for a path below the storage URL.
func (c client) swift(lab *harness.Lab, method, path string, payload []byte, headers http.Header) harness.S3Response {
	lab.T.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, method, c.storage+path, bytes.NewReader(payload))
	if err != nil {
		lab.T.Fatal(err)
	}
	for key, values := range headers {
		request.Header[key] = slices.Clone(values)
	}
	request.Header.Set("X-Auth-Token", c.token)
	return harness.HTTPDo(lab.T, c.s3.HTTP, request)
}

// send sends a request without a payload for the object, with the protocol that created it.
func (c client) send(lab *harness.Lab, method string, o object) harness.S3Response {
	lab.T.Helper()
	if o.swift {
		return c.swift(lab, method, o.path, nil, nil)
	}
	return harness.S3Do(lab.T, lab.Ctx, c.s3, "s3", method, o.path, nil, nil)
}

func (c client) createBuckets(lab *harness.Lab, buckets ...string) {
	lab.T.Helper()
	for _, bucket := range buckets {
		harness.S3Require(lab.T, c.swift(lab, http.MethodPut, "/"+bucket, nil, nil), http.StatusCreated)
	}
}

// object is a stored object and what it has in the data pool.
type object struct {
	path  string
	swift bool
	// head is the RADOS object with the attributes: the head object, or the manifest of a
	// large object of Swift.
	head string
	// segments are those of a large object of Swift.
	segments []segment
}

// segment is a segment of a large object: its object in the data pool and its size.
type segment struct {
	Object string
	Size   int64
}

func storeWithOnePut(lab *harness.Lab, c client, payload []byte) object {
	lab.T.Helper()
	const bucket = "tc-s3-single"
	c.createBuckets(lab, bucket)
	o := object{path: "/" + bucket + "/object", head: bucketPrefix(lab, bucket) + "object"}
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, c.s3, "s3", http.MethodPut, o.path, payload, nil), http.StatusOK)
	requireInDataPool(lab, o)
	return o
}

// storeInTwoParts uploads a part of 5 MiB, the smallest one that S3 allows before the last, and
// one with the rest.
func storeInTwoParts(lab *harness.Lab, c client, payload []byte) object {
	lab.T.Helper()
	const bucket, first = "tc-s3-multipart", 5 << 20
	c.createBuckets(lab, bucket)
	o := object{path: "/" + bucket + "/object", head: bucketPrefix(lab, bucket) + "object"}
	harness.S3Multipart(lab.T, lab.Ctx, c.s3, o.path, nil, payload[:first], payload[first:])
	requireInDataPool(lab, o)
	return o
}

// storeDynamicLargeObject stores segments and an object that stands for all objects whose names
// start like those of the segments.
func storeDynamicLargeObject(lab *harness.Lab, c client, payload []byte) object {
	lab.T.Helper()
	const bucket, segmentBucket = "tc-dlo", "tc-dlo-segments"
	c.createBuckets(lab, bucket, segmentBucket)
	o := object{path: "/" + bucket + "/object", swift: true, head: bucketPrefix(lab, bucket) + "object"}
	o.segments, _ = c.storeSegments(lab, segmentBucket, payload)
	const manifest = segmentBucket + "/" + segmentPrefix
	harness.S3Require(lab.T, c.swift(lab, http.MethodPut, o.path, nil, http.Header{"X-Object-Manifest": {manifest}}), http.StatusCreated)
	if got := c.send(lab, http.MethodHead, o).Headers.Get("X-Object-Manifest"); got != manifest {
		lab.T.Fatalf("condition not established: %s is not a dynamic large object over %s (X-Object-Manifest %q)", o.path, manifest, got)
	}
	requireInDataPool(lab, o)
	return o
}

// storeStaticLargeObject stores segments and an object with a list of them.
func storeStaticLargeObject(lab *harness.Lab, c client, payload []byte) object {
	lab.T.Helper()
	const bucket, segmentBucket = "tc-slo", "tc-slo-segments"
	c.createBuckets(lab, bucket, segmentBucket)
	o := object{path: "/" + bucket + "/object", swift: true, head: bucketPrefix(lab, bucket) + "object"}
	var manifest []manifestEntry
	o.segments, manifest = c.storeSegments(lab, segmentBucket, payload)
	document, err := json.Marshal(manifest)
	if err != nil {
		lab.T.Fatal(err)
	}
	harness.S3Require(lab.T, c.swift(lab, http.MethodPut, o.path+"?multipart-manifest=put", document, nil), http.StatusCreated)
	if got := c.send(lab, http.MethodHead, o).Headers.Get("X-Static-Large-Object"); !strings.EqualFold(got, "true") {
		lab.T.Fatalf("condition not established: %s is not a static large object (X-Static-Large-Object %q)", o.path, got)
	}
	requireInDataPool(lab, o)
	return o
}

const segmentPrefix = "segment-"

// manifestEntry describes a segment in the manifest of a static large object.
type manifestEntry struct {
	Path string `json:"path"`
	ETag string `json:"etag"`
	Size int    `json:"size_bytes"`
}

// storeSegments stores the payload in segments of segmentSize.
func (c client) storeSegments(lab *harness.Lab, bucket string, payload []byte) ([]segment, []manifestEntry) {
	lab.T.Helper()
	prefix := bucketPrefix(lab, bucket)
	var segments []segment
	var manifest []manifestEntry
	for data := range slices.Chunk(payload, segmentSize) {
		name := fmt.Sprintf("%s%04d", segmentPrefix, len(segments))
		path := "/" + bucket + "/" + name
		stored := c.swift(lab, http.MethodPut, path, data, nil)
		harness.S3Require(lab.T, stored, http.StatusCreated)
		segments = append(segments, segment{Object: prefix + name, Size: int64(len(data))})
		manifest = append(manifest, manifestEntry{Path: path, ETag: strings.Trim(stored.Headers.Get("ETag"), `"`), Size: len(data)})
	}
	return segments, manifest
}

// bucketPrefix returns what the names of all objects of the bucket start with in the data pool.
func bucketPrefix(lab *harness.Lab, bucket string) string {
	lab.T.Helper()
	stats := harness.Decode[struct{ Marker string }](lab.T, string(harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "bucket", "stats", "--bucket", bucket)))
	if stats.Marker == "" {
		lab.T.Fatalf("bucket stats of %s: no marker", bucket)
	}
	return stats.Marker + "_"
}

// requireInDataPool requires that the data pool has the head and the segments under the names
// that the observation looks for.
func requireInDataPool(lab *harness.Lab, o object) {
	lab.T.Helper()
	listed := strings.Fields(lab.Exec("timeout", "60", "rados", "-p", dataPool, "ls"))
	names := []string{o.head}
	for _, s := range o.segments {
		names = append(names, s.Object)
	}
	for _, name := range names {
		if !slices.Contains(listed, name) {
			lab.T.Fatalf("condition not established: the data pool has no object %s: %v", name, listed)
		}
	}
}

// requireLength requires the answer to a plain HEAD: 200, the length of the payload and no
// body.
func requireLength(t *testing.T, r harness.S3Response, size int) {
	t.Helper()
	if length := r.Headers.Get("Content-Length"); r.Code != http.StatusOK || length != strconv.Itoa(size) || len(r.Body) != 0 {
		t.Fatalf("condition not established: %s answered %d with Content-Length %q and %d body bytes, want 200, %d and none", r.Operation, r.Code, length, len(r.Body), size)
	}
}

// requirePayload requires the answer to a full GET: 200 and exactly the payload.
func requirePayload(t *testing.T, r harness.S3Response, payload []byte) {
	t.Helper()
	if r.Code != http.StatusOK || !bytes.Equal(r.Body, payload) {
		t.Fatalf("condition not established: %s answered %d with %d bytes, want 200 and the %d bytes of the payload", r.Operation, r.Code, len(r.Body), len(payload))
	}
}
