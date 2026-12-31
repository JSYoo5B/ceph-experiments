package part_number_get_returns_ciphertext

import (
	"bytes"
	"crypto/md5"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "tc-part-number"

// parts are the two parts of both objects.
type parts struct{ first, second []byte }

// newCustomerKey returns the request headers of a new SSE-C key. Nothing logs them.
func newCustomerKey(t *testing.T) http.Header {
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

// upload stores the parts as one object. Every request of the upload has the key, if there is
// one.
func upload(lab *harness.Lab, name string, key http.Header, p parts) {
	lab.T.Helper()
	u := harness.S3StartUpload(lab.T, lab.Ctx, lab.S3, "/"+bucket+"/"+name, key)
	u.Part(lab.T, p.first, key)
	u.Part(lab.T, p.second, key)
	u.Complete(lab.T, key)
}

// The contents of an answer.
const (
	part   = "the first part"
	object = "the whole object"
	other  = "other bytes"
)

// answer is the status, the length and the content of an answer to a read.
type answer struct {
	Status, Length int
	Content        string
}

func (a answer) success() bool {
	return a.Status == http.StatusOK || a.Status == http.StatusPartialContent
}

func read(lab *harness.Lab, path string, key http.Header, p parts) answer {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+bucket+"/"+path, nil, key)
	a := answer{r.Code, len(r.Body), content(r.Body, p)}
	lab.T.Logf("GET %s: %+v", path, a)
	return a
}

func content(body []byte, p parts) string {
	rest, found := bytes.CutPrefix(body, p.first)
	switch {
	case found && len(rest) == 0:
		return part
	case found && bytes.Equal(rest, p.second):
		return object
	}
	return other
}

func requireWhole(t *testing.T, a answer) {
	t.Helper()
	if !a.success() || a.Content != object {
		t.Fatalf("control not established: the whole encrypted object: %+v", a)
	}
}

func requireData(t *testing.T, a answer) {
	t.Helper()
	if !a.success() || a.Content == other {
		t.Fatalf("control not established: the part without encryption: %+v", a)
	}
}
