package admin_copy_to_self_crash_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const userBucket, systemBucket = "/tc-user", "/tc-system"

// TestCopyToSelf reports whether a copy of an object onto itself without a
// change crashes the gateway when a system user sends it.
func TestCopyToSelf(t *testing.T) {
	// Given an ordinary and a system user with an object each. The gateway
	// refuses the ordinary one to copy the object onto itself, and the system
	// user can copy its object to another key.
	lab := harness.Start(t)
	system := createSystemUser(t, lab)
	// The buckets go with the cluster: a crashed gateway cannot purge them.
	store(t, lab, lab.S3, userBucket)
	store(t, lab, system, systemBucket)
	if r := copyObject(t, lab, lab.S3, userBucket, "/object"); !r.refused() {
		t.Fatalf("control not established: an ordinary user copies an object onto itself: %+v", r)
	}
	if r := copyObject(t, lab, system, systemBucket, "/other"); r.Status != http.StatusOK {
		t.Fatalf("control not established: the system user copies an object to another key: %+v", r)
	}

	// When the system user copies its object onto itself.
	r := copyObject(t, lab, system, systemBucket, "/object")

	// Then an affected gateway crashes on the destination that it did not set
	// up, and a fixed one makes or refuses the copy and keeps the object.
	lab.Report(judge(r, readGateway(t, lab, r), send(t, lab, system, http.MethodGet, systemBucket+"/object", nil)))
}

// objectData is what every object of the test has.
const objectData = "bytes of the object"

func createSystemUser(t *testing.T, lab *harness.Lab) harness.S3Client {
	t.Helper()
	document := harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "user", "create", "--uid", "tc-system", "--display-name", "System", "--system")
	var user struct {
		Keys []struct {
			AccessKey string `json:"access_key"`
			SecretKey string `json:"secret_key"`
		} `json:"keys"`
	}
	// The document has credentials, so it is not printed.
	if err := json.Unmarshal(document, &user); err != nil || len(user.Keys) != 1 {
		t.Fatalf("the system user has %d key pairs (%v)", len(user.Keys), err)
	}
	client := lab.S3
	client.AccessKey, client.SecretKey = user.Keys[0].AccessKey, user.Keys[0].SecretKey
	return client
}

// store creates bucket with an object.
func store(t *testing.T, lab *harness.Lab, client harness.S3Client, bucket string) {
	t.Helper()
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, client, "s3", http.MethodPut, bucket, nil, nil), http.StatusOK)
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, client, "s3", http.MethodPut, bucket+"/object", []byte(objectData), nil), http.StatusOK)
}

// copyObject copies the object of bucket to key without any other header.
func copyObject(t *testing.T, lab *harness.Lab, client harness.S3Client, bucket, key string) reply {
	t.Helper()
	return send(t, lab, client, http.MethodPut, bucket+key, http.Header{"X-Amz-Copy-Source": {bucket + "/object"}})
}

// send sends a signed request without a payload. Unlike harness.S3Do it returns
// a lost connection.
func send(t *testing.T, lab *harness.Lab, client harness.S3Client, method, path string, headers http.Header) reply {
	t.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, method, client.Endpoint+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, values := range headers {
		request.Header[name] = values
	}
	harness.S3Sign(request, client, nil, time.Now(), "s3")
	response, err := client.HTTP.Do(request)
	if lab.Ctx.Err() != nil {
		t.Fatal(lab.Ctx.Err())
	}
	if err != nil {
		t.Logf("%s %s: %v", method, path, err)
		return reply{Lost: true}
	}
	body, err := io.ReadAll(response.Body)
	if err := errors.Join(err, response.Body.Close()); err != nil {
		t.Fatal(err)
	}
	r := reply{Status: response.StatusCode, Code: harness.S3ErrorCode(body), Body: string(body)}
	t.Logf("%s %s: status %d %s", method, path, r.Status, r.Code)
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
