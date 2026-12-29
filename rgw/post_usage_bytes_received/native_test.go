package post_usage_bytes_received_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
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
	// Each upload has its own user and bucket, so the usage log keeps the
	// two apart by more than the name of the operation.
	putUser    = "tc-usage-put"
	postUser   = "tc-usage-post"
	putBucket  = "tc-usage-put"
	postBucket = "tc-usage-post"
	uploadKey  = "payload"
	// The payload of both uploads. It is larger than any form overhead, so
	// a count of the form without the file cannot pass for the payload.
	uploadSize = 1 << 20
	// How long a presigned request stays valid, in seconds.
	presignValidity = 600
)

// TestRGWPostUploadUsageBytesReceived reports whether the usage log holds zero
// received bytes for a browser form upload.
func TestRGWPostUploadUsageBytesReceived(t *testing.T) {
	// Given a gateway that logs usage, and two users with one bucket each. The
	// log holds the creation of the buckets and no upload.
	lab := harness.Start(t)
	c := &usageCase{lab: lab, last: map[string]bucketUsage{}}
	put, post := c.newUploader(t, putUser, putBucket), c.newUploader(t, postUser, postBucket)
	c.requireLogging(t, put)
	c.requireLogging(t, post)

	// When the same payload is uploaded through a presigned PUT and through a
	// presigned form POST, neither with an Authorization header.
	payload := newPayload(t)
	c.uploadByPut(t, put, payload)
	form := c.uploadByForm(t, post, payload)
	c.requireStored(t, payload, put, post)

	// Then an affected gateway logs no received bytes for the POST, and a fixed
	// one at least the payload. Both log exactly the payload for the PUT.
	putUsage, postUsage := c.waitUploaded(t, put, categoryPut), c.waitUploaded(t, post, categoryPost)
	lab.Report(judgeUploads(putUsage, postUsage, uint64(len(payload)), uint64(form)))
}

// usageCase is the gateway with its usage log.
type usageCase struct {
	lab *harness.Lab
	// last is the previous reading of the usage log per bucket.
	last map[string]bucketUsage
}

func (c *usageCase) newUploader(t *testing.T, name, bucket string) uploader {
	t.Helper()
	user, err := c.lab.Gateway.CreateUser(c.lab.Ctx, rgw.UserConfig{ID: name, DisplayName: "usage of uploads"})
	if err != nil {
		t.Fatal(err)
	}
	u := uploader{user: name, bucket: bucket, s3: c.lab.S3}
	u.s3.AccessKey, u.s3.SecretKey, err = user.CreationKey().Credentials()
	if err != nil {
		t.Fatal(err)
	}
	harness.S3Require(t, harness.S3Do(t, c.lab.Ctx, u.s3, "s3", http.MethodPut, "/"+bucket, nil, nil), http.StatusOK)
	return u
}

// usage reads the usage log of an uploader's bucket. Every read of a bucket is
// compared with the one before it.
func (c *usageCase) usage(ctx context.Context, u uploader) (bucketUsage, error) {
	report, err := c.lab.Gateway.Admin(ctx, "usage", "show", "--uid", u.user, "--show-log-entries=true", "--show-log-sum=false")
	if err != nil {
		return nil, err
	}
	got, err := parseUsage(report, u.user, u.bucket)
	if err != nil {
		return nil, err
	}
	if err := usageGrew(c.last[u.bucket], got); err != nil {
		return nil, err
	}
	c.last[u.bucket] = got
	return got, nil
}

// requireLogging waits until the usage log holds the creation of the
// uploader's bucket: usage logging is enabled, and its flush reaches the log
// before any upload is sent.
func (c *usageCase) requireLogging(t *testing.T, u uploader) {
	t.Helper()
	seen, err := harness.Poll(c.lab.Ctx, 2*time.Minute, 30*time.Second, time.Second, func(probe context.Context) (bucketUsage, bool, error) {
		got, err := c.usage(probe, u)
		_, created := got[categoryCreateBucket]
		return got, created, err
	})
	t.Logf("RGW_POST_USAGE usage step=created bucket=%s reads=%d after=%s usage=%+v", u.bucket, seen.Attempts, seen.Elapsed.Round(time.Millisecond), seen.Value)
	if err != nil {
		t.Fatalf("condition not established: the usage log does not hold the creation of %s, so usage logging is not enabled or not flushed: %v", u.bucket, err)
	}
	if err := requireLogging(seen.Value); err != nil {
		t.Fatalf("bucket %s: %v", u.bucket, err)
	}
}

func newPayload(t *testing.T) []byte {
	t.Helper()
	payload := make([]byte, uploadSize)
	if _, err := rand.NewChaCha8([32]byte{1}).Read(payload); err != nil {
		t.Fatal(err)
	}
	return payload
}

func (c *usageCase) uploadByPut(t *testing.T, u uploader, payload []byte) {
	t.Helper()
	request, err := http.NewRequestWithContext(c.lab.Ctx, http.MethodPut, u.presignedPut(t, time.Now().UTC()), bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	harness.S3Require(t, harness.HTTPDo(t, u.s3.HTTP, request), http.StatusOK)
}

// uploadByForm returns the size of the request body.
func (c *usageCase) uploadByForm(t *testing.T, u uploader, payload []byte) int {
	t.Helper()
	form, contentType := u.postForm(t, time.Now().UTC(), payload)
	request, err := http.NewRequestWithContext(c.lab.Ctx, http.MethodPost, u.s3.Endpoint+"/"+u.bucket, bytes.NewReader(form))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", contentType)
	harness.S3Require(t, harness.HTTPDo(t, u.s3.HTTP, request), http.StatusNoContent)
	t.Logf("RGW_POST_USAGE uploads payload=%d post-body=%d", len(payload), len(form))
	return len(form)
}

// requireStored requires that every uploader's object reads back the payload.
func (c *usageCase) requireStored(t *testing.T, payload []byte, uploaders ...uploader) {
	t.Helper()
	for _, u := range uploaders {
		stored := harness.S3Do(t, c.lab.Ctx, u.s3, "s3", http.MethodGet, "/"+u.bucket+"/"+uploadKey, nil, nil)
		if stored.Code != http.StatusOK || !bytes.Equal(stored.Body, payload) {
			t.Fatalf("condition not established: %s answered %d with %d bytes, want 200 and the %d bytes of the payload", stored.Operation, stored.Code, len(stored.Body), len(payload))
		}
	}
}

// waitUploaded reads the usage log until it holds the upload of category and
// returns its counters.
func (c *usageCase) waitUploaded(t *testing.T, u uploader, category string) *usageCounters {
	t.Helper()
	seen, err := harness.Poll(c.lab.Ctx, 2*time.Minute, 30*time.Second, time.Second, func(probe context.Context) (*usageCounters, bool, error) {
		got, err := c.usage(probe, u)
		if err != nil {
			return nil, false, err
		}
		found, err := uploaded(got, category)
		return found, found != nil, err
	})
	t.Logf("RGW_POST_USAGE usage step=uploaded bucket=%s category=%s reads=%d after=%s usage=%+v", u.bucket, category, seen.Attempts, seen.Elapsed.Round(time.Millisecond), c.last[u.bucket])
	if err != nil {
		t.Fatalf("usage not observed: the usage log of %s does not hold a %s: %v", u.bucket, category, err)
	}
	return seen.Value
}

// uploader is one user of the case with its bucket: the S3 client of the
// user's key, which signs the requests that are not under test.
type uploader struct {
	user, bucket string
	s3           harness.S3Client
}

// scope returns the credential scope of a request signed on day.
func (u uploader) scope(day string) string {
	return day + "/" + u.s3.Region + "/s3/aws4_request"
}

// sign returns the SigV4 signature of text on day.
func (u uploader) sign(day, text string) string {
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
func (u uploader) presignedPut(t *testing.T, now time.Time) string {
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
func (u uploader) postForm(t *testing.T, now time.Time, payload []byte) ([]byte, string) {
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
