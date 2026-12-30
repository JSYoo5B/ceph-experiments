package cors_wildcard_space_crash_test

import (
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket = "/tc-cors"
	object = bucket + "/object"
	origin = "http://example.com"
)

// TestCORSWildcardSpace reports whether a CORS rule whose origin is a star and a
// space crashes the gateway at the next cross-origin request.
func TestCORSWildcardSpace(t *testing.T) {
	// Given an object that everybody may read. With a rule for "http://*" the
	// gateway allows a preflight request.
	lab := harness.Start(t)
	// The bucket goes with the cluster: a crashed gateway cannot purge it.
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket, nil, nil), http.StatusOK)
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, object, []byte("object"),
		http.Header{"X-Amz-Acl": {"public-read"}}), http.StatusOK)
	allowOrigin(t, lab, "http://*")
	if r := preflight(t, lab); r.Status != http.StatusOK || r.AllowOrigin == "" {
		t.Fatalf("control not established: a preflight for an allowed origin: %+v", r)
	}

	// When the origin of the rule is "* " and the same preflight arrives. A
	// request without an origin does not use the rule.
	allowOrigin(t, lab, "* ")
	if r := get(t, lab); r.Status != http.StatusOK {
		t.Fatalf("control not established: a GET without an origin: %+v", r)
	}
	r := preflight(t, lab)

	// Then an affected gateway crashes on the empty list of parts of the origin,
	// and a fixed one answers and keeps serving.
	lab.Report(judge(r, readGateway(t, lab, r), get(t, lab)))
}

// allowOrigin replaces the CORS rules of the bucket with one for GET requests
// from origin, and requires that the gateway stored it as it is.
func allowOrigin(t *testing.T, lab *harness.Lab, origin string) {
	t.Helper()
	rule := "<CORSConfiguration><CORSRule><AllowedMethod>GET</AllowedMethod><AllowedOrigin>" + origin + "</AllowedOrigin></CORSRule></CORSConfiguration>"
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket+"?cors", []byte(rule), nil), http.StatusOK)
	r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, bucket+"?cors", nil, nil)
	harness.S3Require(t, r, http.StatusOK)
	if got := storedOrigin(r.Body); got != origin {
		t.Fatalf("the rule has the origin %q, want %q", got, origin)
	}
}

func preflight(t *testing.T, lab *harness.Lab) reply {
	t.Helper()
	return send(t, lab, http.MethodOptions, http.Header{"Origin": {origin}, "Access-Control-Request-Method": {http.MethodGet}})
}

func get(t *testing.T, lab *harness.Lab) reply {
	t.Helper()
	return send(t, lab, http.MethodGet, nil)
}

// send sends an anonymous request for the object.
func send(t *testing.T, lab *harness.Lab, method string, headers http.Header) reply {
	t.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, method, lab.S3.Endpoint+object, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, values := range headers {
		request.Header[name] = values
	}
	response, err := lab.S3.HTTP.Do(request)
	if lab.Ctx.Err() != nil {
		t.Fatal(lab.Ctx.Err())
	}
	if err != nil {
		t.Logf("%s: %v", method, err)
		return reply{Lost: true}
	}
	if err := response.Body.Close(); err != nil {
		t.Fatal(err)
	}
	r := reply{Status: response.StatusCode, AllowOrigin: response.Header.Get("Access-Control-Allow-Origin")}
	t.Logf("%s: %+v", method, r)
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
