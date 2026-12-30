package post_object_policy_crash_test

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

const (
	bucket = "tc-post-policy"
	data   = "bytes of the form"
	// readPolicy lets everybody read the objects. It does not concern uploads.
	readPolicy = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":"*","Action":"s3:GetObject","Resource":"arn:aws:s3:::` + bucket + `/*"}]}`
)

// TestPostObjectWithBucketPolicy reports whether a form upload to a bucket with
// a policy crashes the gateway.
func TestPostObjectWithBucketPolicy(t *testing.T) {
	// Given a bucket that takes a form upload without a policy, and a PUT with
	// one.
	lab := harness.Start(t)
	// The bucket goes with the cluster: a crashed gateway cannot purge it.
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket, nil, nil), http.StatusOK)
	if r := post(t, lab, "without-policy"); r.Lost || r.Status != http.StatusNoContent {
		t.Fatalf("control not established: a form upload without a bucket policy: %+v", r)
	}
	if r := get(t, lab, "without-policy"); r != stored {
		t.Fatalf("control not established: the object of the first form: %+v", r)
	}
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"?policy", []byte(readPolicy), nil), http.StatusOK, http.StatusNoContent)
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"/put", []byte(data), nil), http.StatusOK)

	// When the same form arrives for another key.
	r := post(t, lab, "with-policy")

	// Then an affected gateway crashes on the object without a bucket, and a
	// fixed one stores it.
	lab.Report(judge(r, readGateway(t, lab, r), get(t, lab, "with-policy")))
}

// post sends a form for key that the user of the lab signed for the bucket.
func post(t *testing.T, lab *harness.Lab, key string) reply {
	t.Helper()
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
			t.Fatal(err)
		}
	}
	file, err := form.CreateFormFile("file", key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte(data)); err != nil {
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
	return send(t, lab, "form for "+key, request)
}

// get reads an object as the user of the lab.
func get(t *testing.T, lab *harness.Lab, key string) reply {
	t.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, http.MethodGet, lab.S3.Endpoint+"/"+bucket+"/"+key, nil)
	if err != nil {
		t.Fatal(err)
	}
	harness.S3Sign(request, lab.S3, nil, time.Now(), "s3")
	return send(t, lab, "GET "+key, request)
}

// send returns the answer to a request. Unlike harness.HTTPDo it returns a lost
// connection.
func send(t *testing.T, lab *harness.Lab, name string, request *http.Request) reply {
	t.Helper()
	response, err := lab.S3.HTTP.Do(request)
	if lab.Ctx.Err() != nil {
		t.Fatal(lab.Ctx.Err())
	}
	if err != nil {
		t.Logf("%s: %v", name, err)
		return reply{Lost: true}
	}
	body, err := io.ReadAll(response.Body)
	if err := errors.Join(err, response.Body.Close()); err != nil {
		t.Fatal(err)
	}
	r := reply{Status: response.StatusCode, Body: string(body)}
	t.Logf("%s: %+v", name, r)
	return r
}

// readGateway reads the state and the log of the gateway. radosgw is the first
// process of its container, so the container stops with it. After a lost
// connection it gets a minute to write its report and end.
func readGateway(t *testing.T, lab *harness.Lab, r reply) gateway {
	t.Helper()
	state, err := lab.Gateway.State(lab.Ctx)
	for deadline := time.Now().Add(time.Minute); err == nil && r.Lost && state.Running && time.Now().Before(deadline); {
		time.Sleep(time.Second)
		state, err = lab.Gateway.State(lab.Ctx)
	}
	if err != nil {
		t.Fatal(err)
	}
	logs, err := lab.Gateway.Logs(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	log, err := io.ReadAll(logs)
	if err := errors.Join(err, logs.Close()); err != nil {
		t.Fatal(err)
	}
	g := gateway{Running: state.Running, Crash: crashReport(string(log))}
	t.Logf("gateway running %t, exit code %d, crash report:\n%s", g.Running, state.ExitCode, g.Crash)
	return g
}
