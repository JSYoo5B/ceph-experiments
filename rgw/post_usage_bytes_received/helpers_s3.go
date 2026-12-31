package post_usage_bytes_received

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"math/rand/v2"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
)

const (
	uploadKey = "payload"
	// presignValidity is how long a presigned request stays valid, in seconds.
	presignValidity = 600
)

// uploader is one user with a bucket. Its S3 client signs the requests that are not under
// test.
type uploader struct {
	user, bucket string
	s3           harness.S3Client
	// last is the previous reading of the usage log.
	last bucketUsage
}

// newUploader creates a user and its bucket, both with this name.
func newUploader(lab *harness.Lab, name string) *uploader {
	lab.T.Helper()
	user, err := lab.Gateway.CreateUser(lab.Ctx, rgw.UserConfig{ID: name, DisplayName: "usage of uploads"})
	if err != nil {
		lab.T.Fatal(err)
	}
	u := &uploader{user: name, bucket: name, s3: lab.S3}
	u.s3.AccessKey, u.s3.SecretKey, err = user.CreationKey().Credentials()
	if err != nil {
		lab.T.Fatal(err)
	}
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, u.s3, "s3", http.MethodPut, "/"+u.bucket, nil, nil), http.StatusOK)
	return u
}

// randomData returns size bytes, which are the same in every run.
func randomData(t *testing.T, size int) []byte {
	t.Helper()
	data := make([]byte, size)
	if _, err := rand.NewChaCha8([32]byte{1}).Read(data); err != nil {
		t.Fatal(err)
	}
	return data
}

// uploadByPresignedPut uploads the payload and returns the size of the request body.
func uploadByPresignedPut(lab *harness.Lab, u *uploader, payload []byte) int {
	lab.T.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, http.MethodPut, u.presignedPut(lab.T, time.Now().UTC()), bytes.NewReader(payload))
	if err != nil {
		lab.T.Fatal(err)
	}
	harness.S3Require(lab.T, harness.HTTPDo(lab.T, u.s3.HTTP, request), http.StatusOK)
	return len(payload)
}

// uploadByFormPost uploads the payload as a browser form does and returns the size of the
// request body, which also has the fields of the form.
func uploadByFormPost(lab *harness.Lab, u *uploader, payload []byte) int {
	lab.T.Helper()
	form, contentType := u.postForm(lab.T, time.Now().UTC(), payload)
	request, err := http.NewRequestWithContext(lab.Ctx, http.MethodPost, u.s3.Endpoint+"/"+u.bucket, bytes.NewReader(form))
	if err != nil {
		lab.T.Fatal(err)
	}
	request.Header.Set("Content-Type", contentType)
	harness.S3Require(lab.T, harness.HTTPDo(lab.T, u.s3.HTTP, request), http.StatusNoContent)
	return len(form)
}

// requireStored requires that the object reads back as the payload.
func requireStored(lab *harness.Lab, u *uploader, payload []byte) {
	lab.T.Helper()
	stored := harness.S3Do(lab.T, lab.Ctx, u.s3, "s3", http.MethodGet, "/"+u.bucket+"/"+uploadKey, nil, nil)
	if stored.Code != http.StatusOK || !bytes.Equal(stored.Body, payload) {
		lab.T.Fatalf("condition not established: %s answered %d with %d bytes, want 200 and the %d bytes of the payload", stored.Operation, stored.Code, len(stored.Body), len(payload))
	}
}

// scope returns the credential scope of a request signed on day.
func (u *uploader) scope(day string) string {
	return day + "/" + u.s3.Region + "/s3/aws4_request"
}

// sign returns the SigV4 signature of text on day.
func (u *uploader) sign(day, text string) string {
	key := hmacSHA256([]byte("AWS4"+u.s3.SecretKey), day)
	for _, part := range []string{u.s3.Region, "s3", "aws4_request"} {
		key = hmacSHA256(key, part)
	}
	return hex.EncodeToString(hmacSHA256(key, text))
}

func hmacSHA256(key []byte, text string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(text))
	return mac.Sum(nil)
}

func hashSHA256(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// presignedPut returns the URL of a PUT of the upload key that carries its
// authentication in the query, for an unsigned payload.
func (u *uploader) presignedPut(t *testing.T, now time.Time) string {
	t.Helper()
	endpoint, err := url.Parse(u.s3.Endpoint)
	if err != nil {
		t.Fatal(err)
	}
	stamp, day, path := now.Format("20060102T150405Z"), now.Format("20060102"), "/"+u.bucket+"/"+uploadKey
	query := strings.ReplaceAll(url.Values{
		"X-Amz-Algorithm":     {"AWS4-HMAC-SHA256"},
		"X-Amz-Credential":    {u.s3.AccessKey + "/" + u.scope(day)},
		"X-Amz-Date":          {stamp},
		"X-Amz-Expires":       {strconv.Itoa(presignValidity)},
		"X-Amz-SignedHeaders": {"host"},
	}.Encode(), "+", "%20")
	request := strings.Join([]string{http.MethodPut, path, query, "host:" + endpoint.Host + "\n", "host", "UNSIGNED-PAYLOAD"}, "\n")
	text := "AWS4-HMAC-SHA256\n" + stamp + "\n" + u.scope(day) + "\n" + hashSHA256(request)
	return u.s3.Endpoint + path + "?" + query + "&X-Amz-Signature=" + u.sign(day, text)
}

// postForm returns the body and the content type of a browser form upload
// of payload to the upload key: the fields of a signed policy, then the
// file.
func (u *uploader) postForm(t *testing.T, now time.Time, payload []byte) ([]byte, string) {
	t.Helper()
	stamp, day := now.Format("20060102T150405Z"), now.Format("20060102")
	signed := []formField{
		{"x-amz-algorithm", "AWS4-HMAC-SHA256"},
		{"x-amz-credential", u.s3.AccessKey + "/" + u.scope(day)},
		{"x-amz-date", stamp},
	}
	document, err := postPolicy(now.Add(presignValidity*time.Second).Format("2006-01-02T15:04:05Z"), u.bucket, uploadKey, len(payload), signed)
	if err != nil {
		t.Fatal(err)
	}
	policy := base64.StdEncoding.EncodeToString(document)
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	fields := append([]formField{{"key", uploadKey}}, signed...)
	fields = append(fields, formField{"policy", policy}, formField{"x-amz-signature", u.sign(day, policy)})
	for _, field := range fields {
		if err := form.WriteField(field.Name, field.Value); err != nil {
			t.Fatal(err)
		}
	}
	file, err := form.CreateFormFile("file", uploadKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	return body.Bytes(), form.FormDataContentType()
}

// formField is one field of the form of a POST upload.
type formField struct{ Name, Value string }

// postPolicy returns the policy document of a POST upload of exactly size
// bytes to key in bucket, which the fields other than the policy, the
// signature and the file must satisfy. expires is the policy's expiration
// in ISO 8601.
func postPolicy(expires, bucket, key string, size int, fields []formField) ([]byte, error) {
	conditions := []any{map[string]string{"bucket": bucket}, []any{"eq", "$key", key}, []any{"content-length-range", size, size}}
	for _, field := range fields {
		conditions = append(conditions, map[string]string{strings.ToLower(field.Name): field.Value})
	}
	return json.Marshal(map[string]any{"expiration": expires, "conditions": conditions})
}
