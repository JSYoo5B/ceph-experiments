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
	"slices"
	"strings"
	"testing"
	"time"
)

type RGWBackendResponse struct {
	Code      int
	Body      []byte
	Headers   http.Header
	Operation string
}

func RGWBackendSigned(t *testing.T, ctx context.Context, client S3HTTPClient, service, method, path string, payload []byte, headers http.Header) RGWBackendResponse {
	t.Helper()
	request, err := http.NewRequestWithContext(ctx, method, client.Endpoint+path, bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	for key, values := range headers {
		request.Header[key] = slices.Clone(values)
	}
	S3FeatureSign(request, client, payload, time.Now().UTC(), service)
	return RGWBackendDo(t, client.HTTP, request)
}

func RGWBackendDo(t *testing.T, client *http.Client, request *http.Request) RGWBackendResponse {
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
	return RGWBackendResponse{Code: response.StatusCode, Body: body, Headers: response.Header.Clone(), Operation: request.Method + " " + request.URL.EscapedPath()}
}

func RGWBackendRequire(t *testing.T, response RGWBackendResponse, allowed ...int) {
	t.Helper()
	if !slices.Contains(allowed, response.Code) {
		t.Fatalf("native protocol %s status=%d want=%v code=%s (body redacted)", response.Operation, response.Code, allowed, RGWBackendErrorCode(response.Body))
	}
}

// RGWBackendBucketCreator returns the creation step of RGWOwnBuckets for
// client: a signed PUT of the bucket, which counts as created only when RGW
// answers 200. bucket is a name or the path /name.
func RGWBackendBucketCreator(t *testing.T, ctx context.Context, client S3HTTPClient) func(bucket string) error {
	return func(bucket string) error {
		r := RGWBackendSigned(t, ctx, client, "s3", http.MethodPut, "/"+strings.TrimPrefix(bucket, "/"), nil, nil)
		if r.Code != http.StatusOK {
			return fmt.Errorf("status %d code %s", r.Code, RGWBackendErrorCode(r.Body))
		}
		return nil
	}
}

// RGWOwnBuckets creates the buckets names in order with create and records
// each one whose creation succeeded. Before the first creation it registers
// a t.Cleanup that passes exactly the recorded names to teardown, so a
// failed or interrupted creation (create may also stop the test) still
// tears down every bucket already made and never one that was not. It stops
// at the first failed creation and returns its error.
func RGWOwnBuckets(t testing.TB, create func(name string) error, teardown func(created []string), names ...string) error {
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

// This deliberately small test-only SigV4 client avoids adding a native client
// or an SDK dependency. Production consumers can use their ordinary S3 SDK.
type S3HTTPClient struct {
	Endpoint  string
	AccessKey string
	SecretKey string
	Region    string
	HTTP      *http.Client
}

// S3FeatureSign signs every x-amz header, including ACL, retention and temporary session-token
// headers. Keep authentication material out of error output.
func S3FeatureSign(req *http.Request, client S3HTTPClient, payload []byte, now time.Time, service string) {
	names := []string{"host", "x-amz-content-sha256", "x-amz-date"}
	for name := range req.Header {
		name = strings.ToLower(name)
		if strings.HasPrefix(name, "x-amz-") || name == "content-md5" || name == "content-type" {
			names = append(names, name)
		}
	}
	signRequest(req, client, payload, now, service, names)
}

func signRequest(req *http.Request, client S3HTTPClient, payload []byte, now time.Time, service string, names []string) {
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

func RGWBackendErrorCode(body []byte) string {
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
