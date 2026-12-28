package harness

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

type S3Response struct {
	Code      int
	Body      []byte
	Headers   http.Header
	Operation string
}

func S3Do(t *testing.T, ctx context.Context, client S3Client, service, method, path string, payload []byte, headers http.Header) S3Response {
	t.Helper()
	request, err := http.NewRequestWithContext(ctx, method, client.Endpoint+path, bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	for key, values := range headers {
		request.Header[key] = slices.Clone(values)
	}
	S3Sign(request, client, payload, time.Now().UTC(), service)
	return HTTPDo(t, client.HTTP, request)
}

func HTTPDo(t *testing.T, client *http.Client, request *http.Request) S3Response {
	t.Helper()
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return S3Response{Code: response.StatusCode, Body: body, Headers: response.Header.Clone(), Operation: request.Method + " " + request.URL.EscapedPath()}
}

func S3Require(t *testing.T, response S3Response, allowed ...int) {
	t.Helper()
	if !slices.Contains(allowed, response.Code) {
		t.Fatalf("native protocol %s status=%d want=%v code=%s (body redacted)", response.Operation, response.Code, allowed, S3ErrorCode(response.Body))
	}
}

// S3BucketCreator returns the creation step of S3OwnBuckets for
// client: a signed PUT of the bucket, which counts as created only when RGW
// answers 200. bucket is a name or the path /name.
func S3BucketCreator(t *testing.T, ctx context.Context, client S3Client) func(bucket string) error {
	return func(bucket string) error {
		r := S3Do(t, ctx, client, "s3", http.MethodPut, "/"+strings.TrimPrefix(bucket, "/"), nil, nil)
		if r.Code != http.StatusOK {
			return fmt.Errorf("status %d code %s", r.Code, S3ErrorCode(r.Body))
		}
		return nil
	}
}

// S3OwnBuckets creates the buckets names in order with create and records
// each one whose creation succeeded. Before the first creation it registers
// a t.Cleanup that passes exactly the recorded names to teardown, so a
// failed or interrupted creation (create may also stop the test) still
// tears down every bucket already made and never one that was not. It stops
// at the first failed creation and returns its error.
func S3OwnBuckets(t testing.TB, create func(name string) error, teardown func(created []string), names ...string) error {
	t.Helper()
	var created []string
	t.Cleanup(func() { teardown(slices.Clone(created)) })
	for _, name := range names {
		if err := create(name); err != nil {
			return fmt.Errorf("create bucket %s: %w", name, err)
		}
		created = append(created, name)
	}
	return nil
}

// S3Upload is a multipart upload whose parts are uploaded in order. An
// experiment that judges the completion sends Completion to URL itself.
type S3Upload struct {
	// Path is the path of the object, and URL that of requests about the upload.
	Path, URL string
	// Started is the answer to the initiation.
	Started S3Response

	ctx    context.Context
	client S3Client
	etags  []string
}

// S3StartUpload initiates an upload of path with headers and requires its ID.
func S3StartUpload(t *testing.T, ctx context.Context, client S3Client, path string, headers http.Header) *S3Upload {
	t.Helper()
	u := &S3Upload{Path: path, ctx: ctx, client: client}
	u.Started = S3Do(t, ctx, client, "s3", http.MethodPost, path+"?uploads", nil, headers)
	S3Require(t, u.Started, http.StatusOK)
	var initiated struct {
		ID string `xml:"UploadId"`
	}
	if err := xml.Unmarshal(u.Started.Body, &initiated); err != nil || initiated.ID == "" {
		t.Fatalf("initiate %s: no upload ID (%v)", path, err)
	}
	u.URL = path + "?uploadId=" + url.QueryEscape(initiated.ID)
	return u
}

// Part uploads data as the next part and requires an ETag in the answer.
func (u *S3Upload) Part(t *testing.T, data []byte, headers http.Header) S3Response {
	t.Helper()
	number := len(u.etags) + 1
	r := S3Do(t, u.ctx, u.client, "s3", http.MethodPut, fmt.Sprintf("%s&partNumber=%d", u.URL, number), data, headers)
	S3Require(t, r, http.StatusOK)
	etag := r.Headers.Get("ETag")
	if etag == "" {
		t.Fatalf("part %d of %s has no ETag", number, u.Path)
	}
	u.etags = append(u.etags, etag)
	return r
}

// Completion returns the document that completes the upload with its parts.
func (u *S3Upload) Completion() []byte {
	var document strings.Builder
	document.WriteString("<CompleteMultipartUpload>")
	for i, etag := range u.etags {
		fmt.Fprintf(&document, "<Part><PartNumber>%d</PartNumber><ETag>%s</ETag></Part>", i+1, etag)
	}
	document.WriteString("</CompleteMultipartUpload>")
	return []byte(document.String())
}

// Complete completes the upload and requires a result: an error can also
// follow the status 200.
func (u *S3Upload) Complete(t *testing.T, headers http.Header) {
	t.Helper()
	done := S3Do(t, u.ctx, u.client, "s3", http.MethodPost, u.URL, u.Completion(), headers)
	S3Require(t, done, http.StatusOK)
	if result, err := S3ClassifyResultBody(done.Body, "CompleteMultipartUploadResult"); err != nil || result.Error {
		t.Fatalf("complete %s: %+v %v", u.Path, result, err)
	}
}

// S3Multipart stores parts at path as one completed upload with headers on its
// initiation only.
func S3Multipart(t *testing.T, ctx context.Context, client S3Client, path string, headers http.Header, parts ...[]byte) {
	t.Helper()
	u := S3StartUpload(t, ctx, client, path, headers)
	for _, part := range parts {
		u.Part(t, part, nil)
	}
	u.Complete(t, nil)
}

// This deliberately small test-only SigV4 client avoids adding a native client
// or an SDK dependency. Production consumers can use their ordinary S3 SDK.
type S3Client struct {
	Endpoint  string
	AccessKey string
	SecretKey string
	Region    string
	HTTP      *http.Client
}

// S3Sign signs every x-amz header, including ACL, retention and temporary session-token
// headers. Keep authentication material out of error output.
func S3Sign(req *http.Request, client S3Client, payload []byte, now time.Time, service string) {
	names := []string{"host", "x-amz-content-sha256", "x-amz-date"}
	for name := range req.Header {
		name = strings.ToLower(name)
		if strings.HasPrefix(name, "x-amz-") || name == "content-md5" || name == "content-type" {
			names = append(names, name)
		}
	}
	signRequest(req, client, payload, now, service, names)
}

func signRequest(req *http.Request, client S3Client, payload []byte, now time.Time, service string, names []string) {
	now = now.UTC()
	stamp, day := now.Format("20060102T150405Z"), now.Format("20060102")
	payloadHash := S3Hash(payload)
	req.Header.Set("X-Amz-Date", stamp)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	slices.Sort(names)
	names = slices.Compact(names)
	var canonical strings.Builder
	for _, name := range names {
		value := req.Header.Get(name)
		if name == "host" {
			value = req.URL.Host
		}
		canonical.WriteString(name + ":" + strings.Join(strings.Fields(value), " ") + "\n")
	}
	signedHeaders := strings.Join(names, ";")
	canonicalQuery := strings.ReplaceAll(req.URL.Query().Encode(), "+", "%20")
	canonicalRequest := strings.Join([]string{req.Method, S3CanonicalURI(req.URL.Path), canonicalQuery, canonical.String(), signedHeaders, payloadHash}, "\n")
	scope := day + "/" + client.Region + "/" + service + "/aws4_request"
	stringToSign := "AWS4-HMAC-SHA256\n" + stamp + "\n" + scope + "\n" + S3Hash([]byte(canonicalRequest))
	key := S3HMAC([]byte("AWS4"+client.SecretKey), day)
	key = S3HMAC(key, client.Region)
	key = S3HMAC(key, service)
	key = S3HMAC(key, "aws4_request")
	req.Header.Set("Authorization", fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s", client.AccessKey, scope, signedHeaders, hex.EncodeToString(S3HMAC(key, stringToSign))))
}

// AWS4 encodes decoded UTF-8 path bytes using only unreserved characters and
// literal slashes. Go's URL.EscapedPath also permits reserved characters such
// as colon, so it cannot serve as the signed URI. Do not normalize S3 paths or
// encode URL.RawPath a second time; Ceph v20.2.4 rgw_auth_s3.h decodes once and
// applies these same encoding rules to its canonical URI.
func S3CanonicalURI(path string) string {
	if path == "" {
		return "/"
	}
	const uppercaseHex = "0123456789ABCDEF"
	var canonical strings.Builder
	canonical.Grow(len(path))
	for i := range len(path) {
		c := path[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' || c == '~' || c == '/' {
			canonical.WriteByte(c)
		} else {
			canonical.WriteByte('%')
			canonical.WriteByte(uppercaseHex[c>>4])
			canonical.WriteByte(uppercaseHex[c&15])
		}
	}
	return canonical.String()
}

func S3Hash(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func S3HMAC(key []byte, value string) []byte {
	hash := hmac.New(sha256.New, key)
	hash.Write([]byte(value))
	return hash.Sum(nil)
}

func S3ErrorCode(body []byte) string {
	var failure struct {
		Code  string `xml:"Code" json:"Code"`
		Error struct {
			Code string `xml:"Code" json:"Code"`
		} `xml:"Error" json:"Error"`
	}
	if xml.Unmarshal(body, &failure) != nil {
		_ = json.Unmarshal(body, &failure)
	}
	if failure.Code != "" {
		return failure.Code
	}

	if plain := strings.TrimSpace(string(body)); slices.Contains([]string{"AccessDenied", "NoSuchKey", "InvalidTenantName"}, plain) {
		return plain
	}
	return failure.Error.Code
}
