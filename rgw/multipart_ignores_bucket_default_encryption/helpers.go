package multipart_ignores_bucket_default_encryption

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// kmsKey is the key that the gateway has in its configuration (setup.yaml).
const kmsKey = "tc-key"

// textOf returns the data of an object, which repeats its path.
func textOf(path string) string { return strings.Repeat("plain text of "+path+"\n", 4096) }

func putObject(lab *harness.Lab, path, data string) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, path, []byte(data), nil), http.StatusOK)
}

// putMultipart stores the data as the only part of a multipart upload.
func putMultipart(lab *harness.Lab, path, data string) {
	lab.T.Helper()
	harness.S3Multipart(lab.T, lab.Ctx, lab.S3, path, nil, []byte(data))
}

func putDefaultEncryption(lab *harness.Lab, bucket, algorithm, key string) {
	lab.T.Helper()
	putObject(lab, "/"+bucket+"?encryption", `<ServerSideEncryptionConfiguration><Rule><ApplyServerSideEncryptionByDefault><SSEAlgorithm>`+algorithm+
		`</SSEAlgorithm><KMSMasterKeyID>`+key+`</KMSMasterKeyID></ApplyServerSideEncryptionByDefault></Rule></ServerSideEncryptionConfiguration>`)
}

// storage is how an object is stored.
type storage struct {
	// Algorithm and Key are what the gateway reports, empty without encryption.
	Algorithm, Key string
	// PlainText reports whether the data pool has the text of the object.
	PlainText bool
}

var (
	encrypted = storage{Algorithm: "aws:kms", Key: kmsKey}
	plainText = storage{PlainText: true}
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

// readStorage reads how the gateway reports the encryption of an object and looks for its
// text in the data pool. A GET must return the text in any case.
func readStorage(lab *harness.Lab, path string) storage {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, path, nil, nil)
	harness.S3Require(lab.T, r, http.StatusOK)
	if string(r.Body) != textOf(path) {
		lab.T.Fatalf("%s has other data than was stored", path)
	}
	found, err := strconv.Atoi(strings.TrimSpace(lab.Exec("bash", "-ec", countProgram, "count", "plain text of "+path)))
	if err != nil {
		lab.T.Fatal(err)
	}
	s := storage{
		Algorithm: r.Headers.Get("X-Amz-Server-Side-Encryption"),
		Key:       r.Headers.Get("X-Amz-Server-Side-Encryption-Aws-Kms-Key-Id"),
		PlainText: found > 0,
	}
	lab.T.Logf("%s: %+v", path, s)
	return s
}

func requirePlainText(t *testing.T, s storage) {
	t.Helper()
	if s != plainText {
		t.Fatalf("control not established: an object from before the encryption: %+v", s)
	}
}

func requireEncrypted(t *testing.T, s storage) {
	t.Helper()
	if s != encrypted {
		t.Fatalf("control not established: an object of a single request: %+v", s)
	}
}
