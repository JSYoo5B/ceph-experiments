package post_policy_bucket_field_override_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"mime/multipart"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const signedBucket, otherBucket = "tc-post-signed", "tc-post-other"

// TestPostPolicyBucketField reports whether a form field with the name bucket
// lets an upload that was signed for one bucket write into another one.
func TestPostPolicyBucketField(t *testing.T) {
	// Given a form that is signed for one of two buckets of a user. It uploads
	// there and is refused for the other bucket.
	lab := harness.Start(t)
	lab.OwnBuckets(signedBucket, otherBucket)
	if r := post(t, lab, signedBucket, "control", nil); !r.stored() {
		t.Fatalf("control not established: the form for its own bucket: %+v", r)
	}
	if r := post(t, lab, otherBucket, "refused", nil); !r.refused() {
		t.Fatalf("control not established: the form for the other bucket: %+v", r)
	}

	// When the form for the other bucket has a field that names the signed one.
	r := post(t, lab, otherBucket, "target", map[string]string{"bucket": signedBucket})

	// Then an affected version compares the policy with the field and stores the
	// object, and a fixed one compares it with the bucket and refuses.
	lab.Report(judge(r))
}

// post sends a form for key to bucket and looks for the object there. The policy
// of the form allows every key in signedBucket.
func post(t *testing.T, lab *harness.Lab, bucket, key string, fields map[string]string) upload {
	t.Helper()
	policy := base64.StdEncoding.EncodeToString([]byte(`{"expiration":"` + time.Now().UTC().Add(time.Hour).Format("2006-01-02T15:04:05.000Z") +
		`","conditions":[{"bucket":"` + signedBucket + `"},["starts-with","$key",""]]}`))
	mac := hmac.New(sha1.New, []byte(lab.S3.SecretKey))
	mac.Write([]byte(policy))

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	write := func(name, value string) {
		if err := form.WriteField(name, value); err != nil {
			t.Fatal(err)
		}
	}
	write("key", key)
	write("AWSAccessKeyId", lab.S3.AccessKey)
	write("policy", policy)
	write("signature", base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	for name, value := range fields {
		write(name, value)
	}
	file, err := form.CreateFormFile("file", key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte("bytes of the form")); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}

	request, err := http.NewRequestWithContext(lab.Ctx, http.MethodPost, lab.S3.Endpoint+"/"+bucket, &body)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", form.FormDataContentType())
	r := harness.HTTPDo(t, lab.S3.HTTP, request)
	got := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+bucket+"/"+key, nil, nil)
	harness.S3Require(t, got, http.StatusOK, http.StatusNotFound)
	u := upload{Status: r.Code, Code: harness.S3ErrorCode(r.Body), Exists: got.Code == http.StatusOK}
	t.Logf("form for %s with the fields %v: %+v", bucket, fields, u)
	return u
}
