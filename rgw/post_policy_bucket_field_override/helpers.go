package post_policy_bucket_field_override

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

const key = "object"

// result is the answer to a form and whether the bucket in the URL has the object after it.
type result struct {
	Status int
	Code   string
	Exists bool
}

var (
	stored  = result{Status: http.StatusNoContent, Exists: true}
	refused = result{Status: http.StatusForbidden, Code: "AccessDenied"}
)

func requireStored(t *testing.T, r result) {
	t.Helper()
	if r != stored {
		t.Fatalf("control not established: the form for the bucket of its policy: %+v", r)
	}
}

func requireRefused(t *testing.T, r result) {
	t.Helper()
	if r != refused {
		t.Fatalf("control not established: the form for another bucket: %+v", r)
	}
}

// signedPolicy is a policy in base64 and its version 2 signature.
type signedPolicy struct{ policy, signature string }

// signPolicy signs a policy with the conditions, a JSON list, that is valid for an hour.
func signPolicy(lab *harness.Lab, conditions string) signedPolicy {
	expiration := time.Now().UTC().Add(time.Hour).Format("2006-01-02T15:04:05.000Z")
	policy := base64.StdEncoding.EncodeToString([]byte(`{"expiration":"` + expiration + `","conditions":` + conditions + `}`))
	mac := hmac.New(sha1.New, []byte(lab.S3.SecretKey))
	mac.Write([]byte(policy))
	return signedPolicy{policy, base64.StdEncoding.EncodeToString(mac.Sum(nil))}
}

// postForm sends a form with the policy and the additional fields to the bucket and looks
// for the object there.
func postForm(lab *harness.Lab, bucket string, p signedPolicy, fields map[string]string) result {
	lab.T.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	write := func(name, value string) {
		if err := form.WriteField(name, value); err != nil {
			lab.T.Fatal(err)
		}
	}
	write("key", key)
	write("AWSAccessKeyId", lab.S3.AccessKey)
	write("policy", p.policy)
	write("signature", p.signature)
	for name, value := range fields {
		write(name, value)
	}
	file, err := form.CreateFormFile("file", key)
	if err != nil {
		lab.T.Fatal(err)
	}
	if _, err := file.Write([]byte("bytes of the form")); err != nil {
		lab.T.Fatal(err)
	}
	if err := form.Close(); err != nil {
		lab.T.Fatal(err)
	}

	request, err := http.NewRequestWithContext(lab.Ctx, http.MethodPost, lab.S3.Endpoint+"/"+bucket, &body)
	if err != nil {
		lab.T.Fatal(err)
	}
	request.Header.Set("Content-Type", form.FormDataContentType())
	answer := harness.HTTPDo(lab.T, lab.S3.HTTP, request)
	get := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+bucket+"/"+key, nil, nil)
	harness.S3Require(lab.T, get, http.StatusOK, http.StatusNotFound)
	r := result{Status: answer.Code, Code: harness.S3ErrorCode(answer.Body), Exists: get.Code == http.StatusOK}
	lab.T.Logf("form for %s with the fields %v: %+v", bucket, fields, r)
	return r
}
