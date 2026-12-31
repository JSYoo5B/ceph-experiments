package empty_copy_source_header_aborts_rgw

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket = "/tc-copy-source"
	// data is the content of the source and of its copy.
	data = "copy source"
)

// createBucket creates the bucket. It goes away with the cluster, because an aborted gateway
// cannot purge it.
func createBucket(lab *harness.Lab) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket, nil, nil), http.StatusOK)
}

// requireStored requires that a PUT leaves data at the key. A copy has no payload.
func requireStored(lab *harness.Lab, key string, payload []byte, headers http.Header) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket+key, payload, headers), http.StatusOK)
	if !serves(lab, key) {
		lab.T.Fatalf("control not established: %s does not have the bytes of the PUT", key)
	}
}

// putReply is the answer to a PUT, or Lost if the connection ended without one.
type putReply struct {
	Status int
	Code   string
	Lost   bool
}

// put sends a PUT without a payload.
func put(lab *harness.Lab, key string, headers http.Header) putReply {
	lab.T.Helper()
	status, body, err := send(lab, http.MethodPut, key, headers)
	if err := lab.Ctx.Err(); err != nil {
		lab.T.Fatal(err)
	}
	reply := putReply{Status: status, Code: harness.S3ErrorCode(body), Lost: err != nil}
	lab.T.Logf("PUT %s with %v: %+v, %v", key, headers, reply, err)
	return reply
}

// serves tells whether the gateway answers a GET of the key with data.
func serves(lab *harness.Lab, key string) bool {
	lab.T.Helper()
	status, body, err := send(lab, http.MethodGet, key, nil)
	lab.T.Logf("GET %s: status %d, %d bytes, %v", key, status, len(body), err)
	return err == nil && status == http.StatusOK && string(body) == data
}

// send sends a signed request without a payload. Unlike harness.S3Do it returns
// a lost connection.
func send(lab *harness.Lab, method, key string, headers http.Header) (int, []byte, error) {
	lab.T.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, method, lab.S3.Endpoint+bucket+key, nil)
	if err != nil {
		lab.T.Fatal(err)
	}
	for name, values := range headers {
		request.Header[name] = values
	}
	harness.S3Sign(request, lab.S3, nil, time.Now(), "s3")
	response, err := lab.S3.HTTP.Do(request)
	if err != nil {
		return 0, nil, err
	}
	body, err := io.ReadAll(response.Body)
	return response.StatusCode, body, errors.Join(err, response.Body.Close())
}

// gatewayState is what the gateway showed after the PUT.
type gatewayState struct {
	Running bool
	// Assertion is the failed check of the C++ library that ended the gateway,
	// if its log shows one.
	Assertion string
}

// readGateway reads the state and the log of the gateway. radosgw is the first
// process of its container, so the container stops with it. After a lost
// connection it gets a minute to write its report and end.
func readGateway(lab *harness.Lab, reply putReply) gatewayState {
	t := lab.T
	t.Helper()
	state, err := lab.Gateway.State(lab.Ctx)
	for deadline := time.Now().Add(time.Minute); err == nil && reply.Lost && state.Running && time.Now().Before(deadline); {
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
	g := gatewayState{Running: state.Running, Assertion: failedAssertion(string(log))}
	t.Logf("gateway %+v, exit code %d", g, state.ExitCode)
	return g
}

// failedAssertion returns the line of log in which the C++ library reports a
// failed check, if the signal handler of the daemon reports the abort after it.
func failedAssertion(log string) string {
	before, after, found := strings.Cut(log, "Assertion '")
	if !found || !strings.Contains(after, "*** Caught signal (Aborted) **") {
		return ""
	}
	line, _, _ := strings.Cut(after, "\n")
	return before[strings.LastIndex(before, "\n")+1:] + "Assertion '" + line
}
