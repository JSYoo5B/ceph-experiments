package multipart_ignores_bucket_default_encryption_test

import (
	"bytes"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket     = "/tc-encrypted"
	encryption = `<ServerSideEncryptionConfiguration><Rule><ApplyServerSideEncryptionByDefault><SSEAlgorithm>aws:kms</SSEAlgorithm><KMSMasterKeyID>tc-key</KMSMasterKeyID></ApplyServerSideEncryptionByDefault></Rule></ServerSideEncryptionConfiguration>`
)

// countProgram prints how many objects of the data pool have the text $1.
const countProgram = `
pool=default.rgw.buckets.data
# The shell does not see that a command in a process substitution failed.
objects=$(rados --pool "$pool" ls)
n=0
while read -r object; do
	rados --pool "$pool" get "$object" /tmp/object </dev/null
	if grep -qF "$1" /tmp/object; then n=$((n + 1)); fi
done <<<"$objects"
echo "$n"
`

// TestMultipartDefaultEncryption reports whether multipart uploads are stored as
// plain text in a bucket whose default is encryption.
func TestMultipartDefaultEncryption(t *testing.T) {
	// Given a bucket with SSE-KMS as its default. An object that one request
	// stores is encrypted. The search for plain text finds an object from before.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket[1:])
	put := func(path, body string) {
		harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, path, []byte(body), nil), http.StatusOK)
	}
	put(bucket+"/before", text("before"))
	put(bucket+"?encryption", encryption)
	put(bucket+"/single", text("single"))
	if o := read(t, lab, "before"); o != plain {
		t.Fatalf("control not established: an object from before the encryption: %+v", o)
	}
	if o := read(t, lab, "single"); o != encrypted {
		t.Fatalf("control not established: an object of a single request: %+v", o)
	}

	// When a multipart upload without encryption headers stores an object.
	harness.S3Multipart(t, lab.Ctx, lab.S3, bucket+"/multipart", nil, []byte(text("multipart")))

	// Then an affected gateway stored it as plain text, and a fixed one encrypted
	// it.
	lab.Report(judge(read(t, lab, "multipart")))
}

// text returns the data of an object, which repeats its name.
func text(object string) string { return strings.Repeat("plain text of "+object+"\n", 4096) }

// read reads how the gateway reports the encryption of object and looks for its
// text in the data pool. A GET must return the text in any case.
func read(t *testing.T, lab *harness.Lab, object string) state {
	t.Helper()
	r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, bucket+"/"+object, nil, nil)
	harness.S3Require(t, r, http.StatusOK)
	if !bytes.Equal(r.Body, []byte(text(object))) {
		t.Fatalf("%s has other data than was stored", object)
	}
	found, err := strconv.Atoi(strings.TrimSpace(lab.Exec("bash", "-ec", countProgram, "count", "plain text of "+object)))
	if err != nil {
		t.Fatal(err)
	}
	s := state{
		Algorithm: r.Headers.Get("X-Amz-Server-Side-Encryption"),
		Key:       r.Headers.Get("X-Amz-Server-Side-Encryption-Aws-Kms-Key-Id"),
		PlainText: found > 0,
	}
	t.Logf("%s: %+v", object, s)
	return s
}
