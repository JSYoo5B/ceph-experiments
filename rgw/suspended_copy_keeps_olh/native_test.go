package suspended_copy_keeps_olh_test

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	plain, suspended = "/tc-plain", "/tc-suspended"
	data             = "bytes at the time of the copy"
)

// TestCopyInSuspendedBucket reports whether a copy in a bucket with suspended
// versioning is lost with its source.
func TestCopyInSuspendedBucket(t *testing.T) {
	// Given a bucket that never had versioning and one whose versioning was
	// suspended between two uploads of an object. Each has a copy of the object,
	// which can be read.
	lab := harness.Start(t)
	// The buckets go with the cluster: a crashed gateway cannot purge them.
	for _, bucket := range []string{plain, suspended} {
		require(t, send(t, lab, http.MethodPut, bucket, "", nil), http.StatusOK)
	}
	harness.RGWSetVersioning(t, lab.Ctx, lab.S3, suspended, "Enabled")
	for _, bucket := range []string{plain, suspended} {
		require(t, send(t, lab, http.MethodPut, bucket+"/source", "older bytes", nil), http.StatusOK)
	}
	harness.RGWSetVersioning(t, lab.Ctx, lab.S3, suspended, "Suspended")
	for _, bucket := range []string{plain, suspended} {
		require(t, send(t, lab, http.MethodPut, bucket+"/source", data, nil), http.StatusOK)
		require(t, send(t, lab, http.MethodPut, bucket+"/copy", "", http.Header{"X-Amz-Copy-Source": {bucket + "/source"}}), http.StatusOK)
		if r := send(t, lab, http.MethodGet, bucket+"/copy", "", nil); !r.hasData() {
			t.Fatalf("control not established: the copy in %s before the deletion of its source: %+v", bucket, r)
		}
	}

	// When the sources are deleted.
	for _, bucket := range []string{plain, suspended} {
		require(t, send(t, lab, http.MethodDelete, bucket+"/source", "", nil), http.StatusNoContent)
	}

	// Then the copy without versioning is still there. With suspended versioning
	// an affected gateway reads the copy through the deleted source, and a fixed
	// one returns its data.
	control, copied := send(t, lab, http.MethodGet, plain+"/copy", "", nil), send(t, lab, http.MethodGet, suspended+"/copy", "", nil)
	lab.Report(judge(control, copied, readGateway(t, lab, copied)))
}

func require(t *testing.T, r reply, status int) {
	t.Helper()
	if r.Lost || r.Status != status {
		t.Fatalf("got %+v, want status %d", r, status)
	}
}

// send signs and sends a request once. A connection that ends before the whole
// answer arrived is an observation, not a failure.
func send(t *testing.T, lab *harness.Lab, method, path, body string, headers http.Header) reply {
	t.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, method, lab.S3.Endpoint+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for name, values := range headers {
		request.Header[name] = values
	}
	harness.S3Sign(request, lab.S3, []byte(body), time.Now().UTC(), "s3")
	response, err := lab.S3.HTTP.Do(request)
	if lab.Ctx.Err() != nil {
		t.Fatal(lab.Ctx.Err())
	}
	if err != nil {
		t.Logf("%s %s: %v", method, path, err)
		return reply{Lost: true}
	}
	answer, err := io.ReadAll(response.Body)
	if closeErr := response.Body.Close(); err == nil && closeErr != nil {
		t.Fatal(closeErr)
	}
	r := reply{Status: response.StatusCode, Body: string(answer), Lost: err != nil}
	t.Logf("%s %s: status %d %s, %d bytes, complete %t", method, path, r.Status, harness.S3ErrorCode(answer), len(r.Body), !r.Lost)
	return r
}

// readGateway reads the state and the log of the gateway. radosgw is the first process
// of its container, so the container stops with it. After a lost connection it
// gets a minute to write its report and end.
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
	g := gateway{Running: state.Running, Crash: crashInRequest(string(log))}
	t.Logf("gateway running %t, exit code %d, crash in a request:\n%s", g.Running, state.ExitCode, g.Crash)
	return g
}
