package part_number_get_returns_ciphertext_test

import (
	"bytes"
	"crypto/md5"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "/tc-part-number"

// TestPartNumberCiphertext reports whether a read by part number returns the stored
// bytes of an encrypted object.
func TestPartNumberCiphertext(t *testing.T) {
	// Given the same two parts in an object without and in one with SSE-C.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket[1:])
	first, second := bytes.Repeat([]byte("first part 16 b\n"), 5<<16), bytes.Repeat([]byte("last"), 256)
	key := customerKey(t)
	harness.S3Multipart(t, lab.Ctx, lab.S3, bucket+"/plain", nil, first, second)
	upload := harness.S3StartUpload(t, lab.Ctx, lab.S3, bucket+"/encrypted", key)
	upload.Part(t, first, key)
	upload.Part(t, second, key)
	upload.Complete(t, key)

	// When both are read by part number, and the encrypted one also as a whole.
	read := func(path string, headers http.Header) answer {
		r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, bucket+path, nil, headers)
		return answer{r.Code, len(r.Body), content(r.Body, first, second)}
	}
	o := observation{
		Whole:     read("/encrypted", key),
		Plain:     read("/plain?partNumber=1", nil),
		Encrypted: read("/encrypted?partNumber=1", key),
	}

	// Then an affected version returns other bytes for the encrypted part, and a
	// fixed one its data.
	t.Logf("%+v", o)
	lab.Report(judge(o))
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
