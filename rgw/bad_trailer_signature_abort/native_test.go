package bad_trailer_signature_abort_test

import (
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket  = "/tc-trailer"
	payload = "the payload of the upload"
)

// TestTrailerSignature reports whether a wrong signature of a trailer aborts the
// gateway.
func TestTrailerSignature(t *testing.T) {
	// Given a gateway that stores a chunked upload with a signed trailer.
	lab := harness.Start(t)
	// The bucket goes with the cluster: an aborted gateway cannot purge it.
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket, nil, nil), http.StatusOK)
	if r := upload(t, lab, "/correct", false); r.Status != http.StatusOK {
		t.Fatalf("control not established: an upload with a correct trailer: %+v", r)
	}
	if r := get(t, lab, "/correct"); r.Status != http.StatusOK || r.Body != payload {
		t.Fatalf("control not established: the object with a correct trailer: %+v", r)
	}

	// When only the signature of the trailer is wrong.
	r := upload(t, lab, "/wrong", true)

	// Then an affected gateway aborts, and a fixed one refuses the upload and
	// keeps serving.
	lab.Report(judge(r, readGateway(t, lab, r), get(t, lab, "/correct")))
}

func upload(t *testing.T, lab *harness.Lab, object string, wrong bool) reply {
	t.Helper()
	request, err := chunkedUpload(lab.S3, bucket+object, []byte(payload), wrong, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return send(t, lab, request)
}

func get(t *testing.T, lab *harness.Lab, object string) reply {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, lab.S3.Endpoint+bucket+object, nil)
	if err != nil {
		t.Fatal(err)
	}
	harness.S3Sign(request, lab.S3, nil, time.Now(), "s3")
	return send(t, lab, request)
}

func send(t *testing.T, lab *harness.Lab, request *http.Request) reply {
	t.Helper()
	name := request.Method + " " + request.URL.Path
	response, err := lab.S3.HTTP.Do(request.WithContext(lab.Ctx))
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
	r := reply{Status: response.StatusCode}
	if r.Status == http.StatusOK {
		r.Body = string(body)
	} else {
		r.Code = harness.S3ErrorCode(body)
	}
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
	g := gateway{Running: state.Running, Crash: crashReport(string(log)), Cause: abortCause(string(log))}
	t.Logf("gateway running %t, exit code %d, exception %q, crash report:\n%s", g.Running, state.ExitCode, g.Cause, g.Crash)
	return g
}
