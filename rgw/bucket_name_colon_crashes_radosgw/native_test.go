package bucket_name_colon_crashes_radosgw_test

import (
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "/tc-colon"

// TestBucketNameColon reports whether a location request for the bucket name
// "a:" crashes the gateway.
func TestBucketNameColon(t *testing.T) {
	// Given a gateway that answers the location of a bucket and refuses that of
	// a missing one.
	lab := harness.Start(t)
	// The bucket goes with the cluster: a crashed gateway cannot purge it.
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket, nil, nil), http.StatusOK)
	if r := location(t, lab, bucket); r.Status != http.StatusOK {
		t.Fatalf("control not established: the location of the bucket: %+v", r)
	}
	if r := location(t, lab, "/tc-missing"); r.Status != http.StatusNotFound || r.Code != "NoSuchBucket" {
		t.Fatalf("control not established: the location of a missing bucket: %+v", r)
	}

	// When the location of "a:" is requested, a tenant without a bucket.
	r := location(t, lab, "/a:")

	// Then an affected gateway crashes on the bucket that it does not have, and
	// a fixed one refuses the name and keeps serving.
	lab.Report(judge(r, readGateway(t, lab, r), location(t, lab, bucket)))
}

// location sends a signed request for the location of the bucket at path.
// Unlike harness.S3Do it returns a lost connection.
func location(t *testing.T, lab *harness.Lab, path string) reply {
	t.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, http.MethodGet, lab.S3.Endpoint+path+"?location", nil)
	if err != nil {
		t.Fatal(err)
	}
	harness.S3Sign(request, lab.S3, nil, time.Now(), "s3")
	response, err := lab.S3.HTTP.Do(request)
	if lab.Ctx.Err() != nil {
		t.Fatal(lab.Ctx.Err())
	}
	if err != nil {
		t.Logf("location of %s: %v", path, err)
		return reply{Lost: true}
	}
	body, err := io.ReadAll(response.Body)
	if err := errors.Join(err, response.Body.Close()); err != nil {
		t.Fatal(err)
	}
	r := reply{Status: response.StatusCode, Code: harness.S3ErrorCode(body)}
	t.Logf("location of %s: %+v", path, r)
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
