package encrypted_multipart_transition

import (
	"crypto/md5"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const algorithmHeader = "X-Amz-Server-Side-Encryption-Customer-Algorithm"

// object is an object with the encryption headers of all its requests. A plaintext one has
// none.
type object struct {
	bucket, key string
	encryption  http.Header
}

func (o object) path() string { return "/" + o.bucket + "/" + o.key }

// newCustomerKey returns the request headers of a new SSE-C key. Nothing logs them.
func newCustomerKey(t *testing.T) http.Header {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	digest := md5.Sum(key)
	h := http.Header{}
	h.Set(algorithmHeader, "AES256")
	h.Set("X-Amz-Server-Side-Encryption-Customer-Key", base64.StdEncoding.EncodeToString(key))
	h.Set("X-Amz-Server-Side-Encryption-Customer-Key-Md5", base64.StdEncoding.EncodeToString(digest[:]))
	return h
}

// upload stores the parts as one multipart upload. The gateway must accept the encryption.
func upload(lab *harness.Lab, o object, parts [][]byte) {
	lab.T.Helper()
	u := harness.S3StartUpload(lab.T, lab.Ctx, lab.S3, o.path(), o.encryption)
	if got := u.Started.Headers.Get(algorithmHeader); got != o.encryption.Get(algorithmHeader) {
		lab.T.Fatalf("condition not established: the start of the upload of %s returned the encryption %q", o.path(), got)
	}
	for _, part := range parts {
		u.Part(lab.T, part, o.encryption)
	}
	u.Complete(lab.T, o.encryption)
}

// moveToClass installs a rule that moves the objects under prefix after a day and runs one
// lifecycle pass. setup.yaml shortens a day to two seconds and disables the passes in the
// background.
func moveToClass(lab *harness.Lab, bucket, prefix, class string) {
	lab.T.Helper()
	rule := `<LifecycleConfiguration><Rule><ID>move</ID><Prefix>` + prefix + `</Prefix><Status>Enabled</Status><Transition><Days>1</Days><StorageClass>` + class + `</StorageClass></Transition></Rule></LifecycleConfiguration>`
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"?lifecycle", []byte(rule), nil), http.StatusOK)
	// Age the objects beyond a full debug day before the pass.
	time.Sleep(4 * time.Second)
	harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "lc", "process", "--bucket", bucket)
}

// requireClass requires that a HEAD reports the storage class and the encryption with which
// the object was written.
func requireClass(lab *harness.Lab, o object, class string) {
	lab.T.Helper()
	head := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodHead, o.path(), nil, o.encryption)
	harness.S3Require(lab.T, head, http.StatusOK)
	got, algorithm := head.Headers.Get("X-Amz-Storage-Class"), head.Headers.Get(algorithmHeader)
	if got == "" {
		got = "STANDARD"
	}
	if got != class || algorithm != o.encryption.Get(algorithmHeader) {
		lab.T.Fatalf("condition not established: %s has the storage class %q and the encryption %q, want %q and %q", o.path(), got, algorithm, class, o.encryption.Get(algorithmHeader))
	}
	lab.T.Logf("%s has the storage class %s and the encryption %q", o.path(), got, algorithm)
	logPartLengths(lab, o)
}

// logPartLengths logs whether the object has the attribute with its part lengths, which the
// correction writes when it moves an object. It decides nothing.
func logPartLengths(lab *harness.Lab, o object) {
	lab.T.Helper()
	const attribute = "user.rgw.crypt.part-lengths"
	var stat struct {
		Attrs map[string]json.RawMessage `json:"attrs"`
	}
	raw := harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "object", "stat", "--bucket", o.bucket, "--object", o.key)
	if err := json.Unmarshal(raw, &stat); err != nil {
		lab.T.Logf("%s: object stat is not readable: %v", o.path(), err)
		return
	}
	_, found := stat.Attrs[attribute]
	lab.T.Logf("%s has the attribute %s: %t", o.path(), attribute, found)
}
