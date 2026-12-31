package post_object_policy_crash

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "tc-post-policy"

// reply is the answer to a request, or Lost if the connection ended without one.
type reply struct {
	Status int
	Body   string
	Lost   bool
}

// put stores a bucket, its policy or an object. They go with the cluster, because a crashed
// gateway cannot remove them.
func put(lab *harness.Lab, path, data string) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, path, []byte(data), nil), http.StatusOK, http.StatusNoContent)
}

// postForm uploads an object as a form that the owner of the bucket has signed.
func postForm(lab *harness.Lab, key, data string) reply {
	lab.T.Helper()
	policy := base64.StdEncoding.EncodeToString([]byte(`{"expiration":"` + time.Now().UTC().Add(time.Hour).Format("2006-01-02T15:04:05.000Z") +
		`","conditions":[{"bucket":"` + bucket + `"},["starts-with","$key",""]]}`))
	mac := hmac.New(sha1.New, []byte(lab.S3.SecretKey))
	mac.Write([]byte(policy))

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for _, field := range [][2]string{
		{"key", key},
		{"AWSAccessKeyId", lab.S3.AccessKey},
		{"policy", policy},
		{"signature", base64.StdEncoding.EncodeToString(mac.Sum(nil))},
	} {
		if err := form.WriteField(field[0], field[1]); err != nil {
			lab.T.Fatal(err)
		}
	}
	file, err := form.CreateFormFile("file", key)
	if err != nil {
		lab.T.Fatal(err)
	}
	if _, err := file.Write([]byte(data)); err != nil {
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
	return send(lab, "form for "+key, request)
}

// get reads an object as the owner of the bucket.
func get(lab *harness.Lab, key string) reply {
	lab.T.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, http.MethodGet, lab.S3.Endpoint+"/"+bucket+"/"+key, nil)
	if err != nil {
		lab.T.Fatal(err)
	}
	harness.S3Sign(request, lab.S3, nil, time.Now(), "s3")
	return send(lab, "GET "+key, request)
}

// send returns the answer to a request. Unlike harness.HTTPDo it returns a lost connection.
func send(lab *harness.Lab, name string, request *http.Request) reply {
	lab.T.Helper()
	response, err := lab.S3.HTTP.Do(request)
	if lab.Ctx.Err() != nil {
		lab.T.Fatal(lab.Ctx.Err())
	}
	if err != nil {
		lab.T.Logf("%s: %v", name, err)
		return reply{Lost: true}
	}
	body, err := io.ReadAll(response.Body)
	if err := errors.Join(err, response.Body.Close()); err != nil {
		lab.T.Fatal(err)
	}
	r := reply{Status: response.StatusCode, Body: string(body)}
	lab.T.Logf("%s: %+v", name, r)
	return r
}

func requireStored(t *testing.T, upload reply, g gateway, object, want reply) {
	t.Helper()
	if upload.Lost || upload.Status != http.StatusNoContent || !g.healthy() || object != want {
		t.Fatalf("control not established: a form upload without a bucket policy: %+v, %+v, object %+v", upload, g, object)
	}
}
