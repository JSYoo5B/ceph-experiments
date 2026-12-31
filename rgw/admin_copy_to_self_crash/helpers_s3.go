package admin_copy_to_self_crash

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// objectData is what every object of the test has.
const objectData = "bytes of the object"

// reply is the answer to a request, or Lost if the connection ended without one.
type reply struct {
	Status int
	Code   string
	Body   string
	Lost   bool
}

func (r reply) made() bool { return r.Status == http.StatusOK && r.Code == "" }

func (r reply) refused() bool {
	return r.Status == http.StatusBadRequest && r.Code == "InvalidRequest"
}

func (r reply) intact() bool { return r.Status == http.StatusOK && r.Body == objectData }

func requireRefused(t *testing.T, r reply) {
	t.Helper()
	if !r.refused() {
		t.Fatalf("control not established: an ordinary user copies an object onto itself: %+v", r)
	}
}

func requireMade(t *testing.T, r reply) {
	t.Helper()
	if !r.made() {
		t.Fatalf("control not established: the system user copies an object to another key: %+v", r)
	}
}

func createSystemUser(lab *harness.Lab) harness.S3Client {
	lab.T.Helper()
	document := harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "user", "create", "--uid", "tc-system", "--display-name", "System", "--system")
	var user struct {
		Keys []struct {
			AccessKey string `json:"access_key"`
			SecretKey string `json:"secret_key"`
		} `json:"keys"`
	}
	// The document has credentials, so it is not printed.
	if err := json.Unmarshal(document, &user); err != nil || len(user.Keys) != 1 {
		lab.T.Fatalf("the system user has %d key pairs (%v)", len(user.Keys), err)
	}
	client := lab.S3
	client.AccessKey, client.SecretKey = user.Keys[0].AccessKey, user.Keys[0].SecretKey
	return client
}

// store creates the bucket with an object. The bucket goes with the cluster, because a
// crashed gateway cannot purge it.
func store(lab *harness.Lab, client harness.S3Client, bucket, key string) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, client, "s3", http.MethodPut, bucket, nil, nil), http.StatusOK)
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, client, "s3", http.MethodPut, bucket+key, []byte(objectData), nil), http.StatusOK)
}

// copyObject copies an object without any other header, so that the copy changes nothing.
func copyObject(lab *harness.Lab, client harness.S3Client, source, destination string) reply {
	lab.T.Helper()
	return send(lab, client, http.MethodPut, destination, http.Header{"X-Amz-Copy-Source": {source}})
}

func get(lab *harness.Lab, client harness.S3Client, path string) reply {
	lab.T.Helper()
	return send(lab, client, http.MethodGet, path, nil)
}

// send sends a signed request without a payload. Unlike harness.S3Do it returns a lost
// connection.
func send(lab *harness.Lab, client harness.S3Client, method, path string, headers http.Header) reply {
	lab.T.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, method, client.Endpoint+path, nil)
	if err != nil {
		lab.T.Fatal(err)
	}
	for name, values := range headers {
		request.Header[name] = values
	}
	harness.S3Sign(request, client, nil, time.Now(), "s3")
	response, err := client.HTTP.Do(request)
	if lab.Ctx.Err() != nil {
		lab.T.Fatal(lab.Ctx.Err())
	}
	if err != nil {
		lab.T.Logf("%s %s: %v", method, path, err)
		return reply{Lost: true}
	}
	body, err := io.ReadAll(response.Body)
	if err := errors.Join(err, response.Body.Close()); err != nil {
		lab.T.Fatal(err)
	}
	r := reply{Status: response.StatusCode, Code: harness.S3ErrorCode(body), Body: string(body)}
	lab.T.Logf("%s %s: status %d %s", method, path, r.Status, r.Code)
	return r
}
