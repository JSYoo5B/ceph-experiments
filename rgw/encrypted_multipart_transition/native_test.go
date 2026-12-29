package encrypted_multipart_transition_test

import (
	"bytes"
	"crypto/md5"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	etBucket    = "lc-encrypted-layout"
	etColdClass = "COLD"
	// The first part is 3,071 bytes longer than 5 MiB, so it ends inside a
	// 4 KiB encryption chunk; the second part is short. Each part's bytes are
	// distinguishable.
	etFirstPart = 5<<20 + 3071
	// The range starts 32 bytes before the part boundary and ends 128 bytes
	// after it.
	etBeforeBoundary = 32
	etAfterBoundary  = 128
	// The crypt attribute that keeps the part lengths of an encrypted
	// multipart object whose manifest no longer shows them.
	etPartLengthsAttr = "user.rgw.crypt.part-lengths"
)

// TestRGWEncryptedMultipartTransition reports whether an SSE-C multipart object
// still decrypts to its plaintext after lifecycle moved it to another pool.
func TestRGWEncryptedMultipartTransition(t *testing.T) {
	// Given a COLD class on its own pool and three objects of the same two
	// parts in STANDARD that read back exactly: an encrypted and a plaintext
	// one under move/, and an encrypted one under keep/.
	lab := harness.Start(t)
	lab.OwnBuckets(etBucket)
	c := newTransitionCase(t, lab)
	moved := c.store(t, "/move/encrypted", c.sse)
	plainControl := c.store(t, "/move/plain", http.Header{})
	keptControl := c.store(t, "/keep/encrypted", c.sse)

	// When a lifecycle pass moves the objects under move/ to COLD. Both
	// controls still read back exactly.
	c.transitionToCold(t, "move/")
	c.requireClass(t, etColdClass, moved, plainControl)
	c.requireClass(t, "STANDARD", keptControl)
	c.requireExact(t, "after", plainControl)
	c.requireExact(t, "after", keptControl)

	// Then an affected version returns other bytes for the moved encrypted
	// object, in full or across the part boundary, and a fixed one the
	// plaintext.
	lab.Report(judgeTransition(c.readObject(t, "after", moved)...))
}

type etCase struct {
	lab *harness.Lab
	// sse are the headers of the customer key.
	sse   http.Header
	whole []byte
	parts [][]byte
}

// etObject is an object with the encryption headers of all its requests.
type etObject struct {
	path    string
	headers http.Header
}

func newTransitionCase(t *testing.T, lab *harness.Lab) *etCase {
	t.Helper()
	parts := [][]byte{bytes.Repeat([]byte("abc123XY"), (etFirstPart+7)/8)[:etFirstPart], bytes.Repeat([]byte("different"), 9000)}
	t.Logf("RGW_ET layout parts=%d,%d boundary=%d range=%d-%d", len(parts[0]), len(parts[1]), etFirstPart, etFirstPart-etBeforeBoundary, etFirstPart+etAfterBoundary)
	return &etCase{lab: lab, sse: customerKey(t), parts: parts, whole: bytes.Join(parts, nil)}
}

// customerKey returns the request headers of a new SSE-C key. Nothing logs them.
func customerKey(t *testing.T) http.Header {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	digest := md5.Sum(key)
	h := http.Header{}
	h.Set("X-Amz-Server-Side-Encryption-Customer-Algorithm", "AES256")
	h.Set("X-Amz-Server-Side-Encryption-Customer-Key", base64.StdEncoding.EncodeToString(key))
	h.Set("X-Amz-Server-Side-Encryption-Customer-Key-Md5", base64.StdEncoding.EncodeToString(digest[:]))
	return h
}

// store uploads the parts to path and requires that the object is in STANDARD
// with the encryption of headers and reads back exactly.
func (c *etCase) store(t *testing.T, path string, headers http.Header) etObject {
	t.Helper()
	object := etObject{path, headers}
	c.upload(t, path, headers)
	c.requireHead(t, "before", object, "STANDARD")
	c.requireExact(t, "before", object)
	c.logStat(t, "before", path)
	return object
}

// transitionToCold installs a rule that moves the objects under prefix after a
// day and runs one lifecycle pass. setup.yaml shortens a day to two seconds and
// disables the passes in the background.
func (c *etCase) transitionToCold(t *testing.T, prefix string) {
	t.Helper()
	rule := []byte(`<LifecycleConfiguration><Rule><ID>move</ID><Prefix>` + prefix + `</Prefix><Status>Enabled</Status><Transition><Days>1</Days><StorageClass>` + etColdClass + `</StorageClass></Transition></Rule></LifecycleConfiguration>`)
	harness.S3Require(t, c.request(t, http.MethodPut, "?lifecycle", rule, nil), http.StatusOK)
	// Age the objects beyond a full debug day before the pass.
	time.Sleep(4 * time.Second)
	harness.RGWAdmin(t, c.lab.Ctx, c.lab.Gateway, "lc", "process", "--bucket", etBucket)
}

// requireClass requires the storage class of objects after the pass.
func (c *etCase) requireClass(t *testing.T, class string, objects ...etObject) {
	t.Helper()
	for _, object := range objects {
		c.requireHead(t, "after", object, class)
		c.logStat(t, "after", object.path)
	}
}

// request sends one signed request with headers and returns its answer.
// The body is read in full; a transport failure stops the test.
func (c *etCase) request(t *testing.T, method, path string, payload []byte, headers http.Header) harness.S3Response {
	t.Helper()
	return harness.S3Do(t, c.lab.Ctx, c.lab.S3, "s3", method, "/"+etBucket+path, payload, headers)
}

// get sends one GET of the object with headers and records the answer
// against want. A transport failure is recorded, not fatal: a gateway that
// fails while it decrypts can cut the body off after the headers.
func (c *etCase) get(t *testing.T, kind, path string, headers http.Header, want etWant) etRead {
	t.Helper()
	request, err := http.NewRequestWithContext(c.lab.Ctx, http.MethodGet, c.lab.S3.Endpoint+"/"+etBucket+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for key, values := range headers {
		request.Header[key] = slices.Clone(values)
	}
	harness.S3Sign(request, c.lab.S3, nil, time.Now().UTC(), "s3")
	response, err := c.lab.S3.HTTP.Do(request)
	if err != nil {
		return observe(kind, want, 0, "", nil, err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	return observe(kind, want, response.StatusCode, response.Header.Get("Content-Range"), body, err)
}

// readObject observes a full GET and a ranged GET across the part boundary.
func (c *etCase) readObject(t *testing.T, stage string, object etObject) []etReading {
	t.Helper()
	first, last := etFirstPart-etBeforeBoundary, etFirstPart+etAfterBoundary
	ranged := object.headers.Clone()
	ranged.Set("Range", fmt.Sprintf("bytes=%d-%d", first, last))
	var readings []etReading
	for _, read := range []struct {
		kind    string
		headers http.Header
		want    etWant
	}{{"full", object.headers, fullWant(c.whole)}, {"range", ranged, rangeWant(c.whole, first, last)}} {
		got := c.get(t, read.kind, object.path, read.headers, read.want)
		t.Logf("RGW_ET %s %s %s exact=%t", stage, object.path, got, got.exact(read.want))
		readings = append(readings, etReading{path: object.path, got: got, want: read.want})
	}
	return readings
}

// requireExact fails the test unless every control read is exact.
func (c *etCase) requireExact(t *testing.T, stage string, object etObject) {
	t.Helper()
	for _, read := range c.readObject(t, stage, object) {
		if !read.got.exact(read.want) {
			t.Fatalf("control failed %s: %s %s", stage, object.path, read.got)
		}
	}
}

// requireHead fails the test unless HEAD reports the storage class and the
// encryption mode the object was written with.
func (c *etCase) requireHead(t *testing.T, stage string, object etObject, class string) {
	t.Helper()
	path, headers := object.path, object.headers
	head := c.request(t, http.MethodHead, path, nil, headers)
	harness.S3Require(t, head, http.StatusOK)
	got := head.Headers.Get("X-Amz-Storage-Class")
	if got == "" {
		got = "STANDARD"
	}
	algorithm := headers.Get("X-Amz-Server-Side-Encryption-Customer-Algorithm")
	t.Logf("RGW_ET %s %s head storage-class=%s sse-c=%q", stage, path, got, head.Headers.Get("X-Amz-Server-Side-Encryption-Customer-Algorithm"))
	if got != class || head.Headers.Get("X-Amz-Server-Side-Encryption-Customer-Algorithm") != algorithm {
		t.Fatalf("condition not established %s: %s storage-class=%q sse-c=%q, want %s and %q", stage, path, got,
			head.Headers.Get("X-Amz-Server-Side-Encryption-Customer-Algorithm"), class, algorithm)
	}
}

// upload completes a two-part multipart upload of the object with headers
// on every request.
func (c *etCase) upload(t *testing.T, path string, headers http.Header) {
	t.Helper()
	const algorithm = "X-Amz-Server-Side-Encryption-Customer-Algorithm"
	u := harness.S3StartUpload(t, c.lab.Ctx, c.lab.S3, "/"+etBucket+path, headers)
	if got := u.Started.Headers.Get(algorithm); got != headers.Get(algorithm) {
		t.Fatalf("condition not established: initiation of %s returned SSE-C %q", path, got)
	}
	for _, part := range c.parts {
		u.Part(t, part, headers)
	}
	u.Complete(t, headers)
}

// logStat logs whether the object carries the part-lengths crypt
// attribute, the record that the correction writes on
// transition. It is evidence only and decides nothing.
func (c *etCase) logStat(t *testing.T, stage, path string) {
	t.Helper()
	var stat struct {
		Attrs map[string]json.RawMessage `json:"attrs"`
	}
	raw := harness.RGWAdmin(t, c.lab.Ctx, c.lab.Gateway, "object", "stat", "--bucket", etBucket, "--object", strings.TrimPrefix(path, "/"))
	if err := json.Unmarshal(raw, &stat); err != nil {
		t.Logf("RGW_ET %s %s stat unreadable: %v", stage, path, err)
		return
	}
	_, parts := stat.Attrs[etPartLengthsAttr]
	t.Logf("RGW_ET %s %s stat %s=%t", stage, path, etPartLengthsAttr, parts)
}
