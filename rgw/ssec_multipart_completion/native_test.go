package ssec_multipart_completion_test

import (
	"bytes"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const ssecBucket = "/tc-ssec-completion"

// TestRGWSSECMultipartCompletion reports whether RGW refuses to complete an
// SSE-C multipart upload without an additional checksum when the completion
// carries no customer key, which S3 completes.
func TestRGWSSECMultipartCompletion(t *testing.T) {
	// Given a gateway that completes a plain upload and, with the right key, an
	// SSE-C upload. It refuses another key, and an upload with a SHA-256
	// checksum also needs the key.
	lab := harness.Start(t)
	lab.OwnBuckets(ssecBucket)
	c := &ssecCase{lab: lab, owner: customerKey(t), other: customerKey(t)}
	c.requirePlainCompleted(t)
	c.requireCompletedWithKey(t)
	c.requireOtherKeyRefused(t)
	c.requireChecksumNeedsKey(t)
	c.requireChecksumCompletedWithKey(t)

	// When an SSE-C upload without a checksum is completed without the key.
	data := payload("omitted key")
	upload := c.start(t, "no-checksum-omitted-key", data, c.owner, false)
	done := c.complete(t, upload, nil)
	c.requireOutcome(t, upload.key, data, done)

	// Then an affected version refuses it because the encryption algorithm is
	// missing, and a fixed one completes the encrypted object.
	lab.Report(judgeOmittedKey(done))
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

type ssecCase struct {
	lab *harness.Lab
	// owner encrypts every SSE-C upload. other is a valid key of no upload.
	owner, other http.Header
}

func payload(name string) []byte {
	return bytes.Repeat([]byte("ssec multipart "+name+" payload\n"), 512)
}

func (c *ssecCase) requirePlainCompleted(t *testing.T) {
	t.Helper()
	data := payload("plain")
	u := c.start(t, "plain", data, nil, false)
	if done := c.complete(t, u, nil); !done.completed() {
		t.Fatalf("unencrypted completion: %s", done)
	}
	c.requireBytes(t, u.key, nil, data)
}

func (c *ssecCase) requireCompletedWithKey(t *testing.T) {
	t.Helper()
	data := payload("correct key")
	u := c.start(t, "no-checksum-correct-key", data, c.owner, false)
	if done := c.complete(t, u, c.owner); !done.completed() {
		t.Fatalf("completion with the correct key: %s", done)
	}
	c.requireEncryptedAtRest(t, u.key, c.owner, data)
}

// requireOtherKeyRefused completes with the other key. That key is well formed
// and its MD5 is correct, so only the comparison with the stored key MD5 can
// refuse it.
func (c *ssecCase) requireOtherKeyRefused(t *testing.T) {
	t.Helper()
	u := c.start(t, "no-checksum-wrong-key", payload("wrong key"), c.owner, false)
	done := c.complete(t, u, c.other)
	if done.Status != http.StatusBadRequest || done.Failure.Code != "InvalidArgument" || !strings.Contains(done.Failure.Message, "MD5") {
		t.Fatalf("completion with another valid key: %s, want 400 InvalidArgument from the key MD5 check", done)
	}
	c.requireAbsent(t, u.key, c.owner)
}

func (c *ssecCase) requireChecksumNeedsKey(t *testing.T) {
	t.Helper()
	u := c.start(t, "sha256-omitted-key", payload("sha256 omitted key"), c.owner, true)
	done := c.complete(t, u, nil)
	if done.Status != http.StatusBadRequest || done.Failure.Code != "InvalidArgument" {
		t.Fatalf("completion of a SHA256 SSE-C upload without the customer key: %s, want 400 InvalidArgument", done)
	}
	c.requireAbsent(t, u.key, c.owner)
}

func (c *ssecCase) requireChecksumCompletedWithKey(t *testing.T) {
	t.Helper()
	data := payload("sha256 correct key")
	u := c.start(t, "sha256-correct-key", data, c.owner, true)
	done := c.complete(t, u, c.owner)
	if !done.completed() {
		t.Fatalf("completion of a SHA256 SSE-C upload with the correct key: %s", done)
	}
	if want := ssecCompositeSHA256(t, u.partSHA256); done.ChecksumSHA256 != want {
		t.Errorf("completion checksum %q, want the composite SHA-256 %q", done.ChecksumSHA256, want)
	}
	c.requireEncryptedAtRest(t, u.key, c.owner, data)
}

// requireOutcome requires that the stored state confirms the answer to a
// completion: the encrypted object after a success and none after a refusal.
func (c *ssecCase) requireOutcome(t *testing.T, key string, data []byte, done ssecCompletion) {
	t.Helper()
	if done.completed() {
		c.requireEncryptedAtRest(t, key, c.owner, data)
		return
	}
	c.requireAbsent(t, key, c.owner)
}

func (c *ssecCase) signed(t *testing.T, method, path string, payload []byte, headers http.Header) harness.S3Response {
	t.Helper()
	return harness.S3Do(t, c.lab.Ctx, c.lab.S3, "s3", method, path, payload, headers)
}

// ssecUpload is one multipart upload of the case with a single part.
type ssecUpload struct {
	key string
	// url is the path of the requests about the upload.
	url      string
	partETag string
	// partSHA256 is the part's base64 SHA-256 when the upload declares the
	// SHA256 checksum algorithm, empty otherwise.
	partSHA256 string
}

// start initiates an upload of key and uploads data as its only part, both with
// the headers of the customer key, if any. sha256Checksum declares the SHA256
// algorithm and adds the part checksum header.
func (c *ssecCase) start(t *testing.T, key string, data []byte, customerKey http.Header, sha256Checksum bool) ssecUpload {
	t.Helper()
	path := ssecBucket + "/" + key
	init := customerKey.Clone()
	if init == nil {
		init = http.Header{}
	}
	if sha256Checksum {
		init.Set("X-Amz-Checksum-Algorithm", "SHA256")
	}
	upload := harness.S3StartUpload(t, c.lab.Ctx, c.lab.S3, path, init)
	started := upload.Started
	u := ssecUpload{key: key, url: upload.URL}
	t.Logf("RGW_SSEC upload=%s key=%s initiate-sse-c-algorithm=%q checksum-algorithm=%q", u.url, key,
		started.Headers.Get("X-Amz-Server-Side-Encryption-Customer-Algorithm"), started.Headers.Get("X-Amz-Checksum-Algorithm"))
	if customerKey.Get("X-Amz-Server-Side-Encryption-Customer-Algorithm") != "" &&
		started.Headers.Get("X-Amz-Server-Side-Encryption-Customer-Algorithm") != "AES256" {
		t.Fatalf("condition not established: initiation of %s does not report SSE-C", path)
	}

	part := customerKey.Clone()
	if part == nil {
		part = http.Header{}
	}
	if sha256Checksum {
		digest := sha256.Sum256(data)
		u.partSHA256 = base64.StdEncoding.EncodeToString(digest[:])
		part.Set("X-Amz-Checksum-Sha256", u.partSHA256)
	}
	uploaded := upload.Part(t, data, part)
	u.partETag = uploaded.Headers.Get("ETag")
	if sha256Checksum && uploaded.Headers.Get("X-Amz-Checksum-Sha256") != u.partSHA256 {
		t.Fatalf("condition not established: part of %s returned checksum %q, want the sent SHA-256", path, uploaded.Headers.Get("X-Amz-Checksum-Sha256"))
	}

	// The upload's checksum algorithm, as RGW stored it, decides which
	// completion rule applies: the initiation echoes it, and ListParts
	// reports it for the upload or as the part's checksum.
	listed := c.signed(t, http.MethodGet, u.url, nil, nil)
	harness.S3Require(t, listed, http.StatusOK)
	var parts struct {
		ChecksumAlgorithm string `xml:"ChecksumAlgorithm"`
		Parts             []struct {
			Number         int    `xml:"PartNumber"`
			ETag           string `xml:"ETag"`
			Size           int64  `xml:"Size"`
			ChecksumSHA256 string `xml:"ChecksumSHA256"`
		} `xml:"Part"`
	}
	if err := xml.Unmarshal(listed.Body, &parts); err != nil || len(parts.Parts) != 1 || parts.Parts[0].Number != 1 || parts.Parts[0].ETag != u.partETag || parts.Parts[0].Size != int64(len(data)) {
		t.Fatalf("condition not established: parts of %s: %+v (%v)", path, parts.Parts, err)
	}
	declared := started.Headers.Get("X-Amz-Checksum-Algorithm")
	t.Logf("RGW_SSEC upload=%s list-parts checksum-algorithm=%q part-etag=%s part-checksum-sha256=%q size=%d",
		u.url, parts.ChecksumAlgorithm, parts.Parts[0].ETag, parts.Parts[0].ChecksumSHA256, parts.Parts[0].Size)
	switch {
	case sha256Checksum && (declared != "SHA256" || parts.Parts[0].ChecksumSHA256 != u.partSHA256 || parts.ChecksumAlgorithm != "" && parts.ChecksumAlgorithm != "SHA256"):
		t.Fatalf("condition not established: upload of %s does not keep the SHA256 checksum algorithm (initiation %q, listed %q)", path, declared, parts.ChecksumAlgorithm)
	case !sha256Checksum && (declared != "" || parts.ChecksumAlgorithm != "" || parts.Parts[0].ChecksumSHA256 != ""):
		t.Fatalf("condition not established: upload of %s without a checksum reports one (initiation %q, listed %q)", path, declared, parts.ChecksumAlgorithm)
	}
	return u
}

// complete sends CompleteMultipartUpload for u with headers. A 200 whose
// body is an S3 Error document counts as a failed completion, with its HTTP
// status kept. A failed upload is aborted at once, so a failed completion
// is never reused by another step; a 200 that is neither a result nor an
// error is aborted too, before the test fails.
func (c *ssecCase) complete(t *testing.T, u ssecUpload, headers http.Header) ssecCompletion {
	t.Helper()
	path := ssecBucket + "/" + u.key
	var body strings.Builder
	body.WriteString("<CompleteMultipartUpload><Part><PartNumber>1</PartNumber><ETag>" + u.partETag + "</ETag>")
	if u.partSHA256 != "" {
		body.WriteString("<ChecksumSHA256>" + u.partSHA256 + "</ChecksumSHA256>")
	}
	body.WriteString("</Part></CompleteMultipartUpload>")
	done := c.signed(t, http.MethodPost, u.url, []byte(body.String()), headers)
	result, unclassified := ssecClassifyCompletion(done.Code, done.Body)
	switch {
	case unclassified != nil:
		aborted := c.signed(t, http.MethodDelete, u.url, nil, nil)
		harness.S3Require(t, aborted, http.StatusNoContent, http.StatusNotFound)
	case result.completed():
	default:
		aborted := c.signed(t, http.MethodDelete, u.url, nil, nil)
		harness.S3Require(t, aborted, http.StatusNoContent)
	}
	t.Logf("RGW_SSEC upload=%s complete status=%d embedded-error=%t code=%s message=%q etag=%s checksum-sha256=%q",
		u.url, result.Status, result.Embedded, result.Failure.Code, result.Failure.Message, result.ETag, result.ChecksumSHA256)
	if unclassified != nil {
		t.Fatalf("completion of %s: %v", path, unclassified)
	}
	return result
}

// requireBytes reads key with a fresh request and headers and requires
// exactly data.
func (c *ssecCase) requireBytes(t *testing.T, key string, headers http.Header, data []byte) harness.S3Response {
	t.Helper()
	r := c.signed(t, http.MethodGet, ssecBucket+"/"+key, nil, headers)
	harness.S3Require(t, r, http.StatusOK)
	if !bytes.Equal(r.Body, data) {
		t.Fatalf("GET %s: %d bytes that differ from the %d uploaded", key, len(r.Body), len(data))
	}
	return r
}

// requireEncryptedAtRest requires that key reads its bytes only with key k:
// without customer headers RGW must refuse the GET, and with k it must
// decrypt to data and report SSE-C.
func (c *ssecCase) requireEncryptedAtRest(t *testing.T, key string, k http.Header, data []byte) {
	t.Helper()
	plain := c.signed(t, http.MethodGet, ssecBucket+"/"+key, nil, nil)
	t.Logf("RGW_SSEC object=%s get-without-key status=%d code=%s", key, plain.Code, harness.S3ErrorCode(plain.Body))
	if plain.Code != http.StatusBadRequest {
		t.Fatalf("GET %s without the customer key answered %d, want 400: the object is not stored with SSE-C", key, plain.Code)
	}
	r := c.requireBytes(t, key, k, data)
	if r.Headers.Get("X-Amz-Server-Side-Encryption-Customer-Algorithm") != "AES256" {
		t.Fatalf("GET %s with the customer key does not report SSE-C", key)
	}
}

// requireAbsent requires that no object key exists after a refused
// completion.
func (c *ssecCase) requireAbsent(t *testing.T, key string, k http.Header) {
	t.Helper()
	r := c.signed(t, http.MethodHead, ssecBucket+"/"+key, nil, k)
	if r.Code != http.StatusNotFound {
		t.Fatalf("HEAD %s after a refused completion answered %d, want 404", key, r.Code)
	}
}

// ssecCompositeSHA256 is the checksum S3 reports for a completed multipart
// upload with SHA256: the SHA-256 of the concatenated part digests, with the
// part count.
func ssecCompositeSHA256(t *testing.T, parts ...string) string {
	t.Helper()
	var joined []byte
	for _, p := range parts {
		raw, err := base64.StdEncoding.DecodeString(p)
		if err != nil {
			t.Fatal(err)
		}
		joined = append(joined, raw...)
	}
	digest := sha256.Sum256(joined)
	return fmt.Sprintf("%s-%d", base64.StdEncoding.EncodeToString(digest[:]), len(parts))
}
