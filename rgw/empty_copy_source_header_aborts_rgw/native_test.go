package empty_copy_source_header_aborts_rgw_test

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket     = "/tc-copy-source"
	copySource = "X-Amz-Copy-Source"
)

// TestEmptyCopySource reports whether a PUT with an empty x-amz-copy-source
// header aborts the gateway.
func TestEmptyCopySource(t *testing.T) {
	// Given a gateway that stores an object from a PUT without the header and
	// copies it with a valid one.
	lab := harness.Start(t)
	// The bucket goes with the cluster: an aborted gateway cannot purge it.
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket, nil, nil), http.StatusOK)
	data := []byte("copy source")
	requireStored(t, lab, "/source", data, nil)
	requireStored(t, lab, "/copy", data, http.Header{copySource: {bucket + "/source"}})

	// When a PUT has the header with an empty value.
	reply := put(t, lab, "/empty", http.Header{copySource: {""}})

	// Then an affected gateway aborts on the first character of the empty name,
	// and a fixed one refuses the request and keeps serving.
	lab.Report(judge(reply, readGateway(t, lab, reply), serves(t, lab, "/source", data)))
}

// requireStored requires that a PUT of key with headers leaves data there. A
// copy has no payload of its own.
func requireStored(t *testing.T, lab *harness.Lab, key string, data []byte, headers http.Header) {
	t.Helper()
	payload := data
	if headers.Get(copySource) != "" {
		payload = nil
	}
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket+key, payload, headers), http.StatusOK)
	if !serves(t, lab, key, data) {
		t.Fatalf("%s does not have the bytes of the PUT", key)
	}
}

// send sends a signed request without a payload. Unlike harness.S3Do it returns
// a lost connection.
func send(t *testing.T, lab *harness.Lab, method, key string, headers http.Header) (int, []byte, error) {
	t.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, method, lab.S3.Endpoint+bucket+key, nil)
	if err != nil {
		t.Fatal(err)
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

// put sends a PUT of key with headers.
func put(t *testing.T, lab *harness.Lab, key string, headers http.Header) putReply {
	t.Helper()
	status, body, err := send(t, lab, http.MethodPut, key, headers)
	if err := lab.Ctx.Err(); err != nil {
		t.Fatal(err)
	}
	reply := putReply{Status: status, Code: harness.S3ErrorCode(body), Lost: err != nil}
	t.Logf("PUT %s with %v: %+v, %v", key, headers, reply, err)
	return reply
}

// serves reports whether the gateway answers a GET of key with data.
func serves(t *testing.T, lab *harness.Lab, key string, data []byte) bool {
	t.Helper()
	status, body, err := send(t, lab, http.MethodGet, key, nil)
	t.Logf("GET %s: status %d, %d bytes, %v", key, status, len(body), err)
	return err == nil && status == http.StatusOK && bytes.Equal(body, data)
}

// readGateway reads the state and the log of the gateway. radosgw is the first
// process of its container, so the container stops with it. After a lost
// connection it gets a minute to write its report and end.
func readGateway(t *testing.T, lab *harness.Lab, reply putReply) gateway {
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
	g := gateway{Running: state.Running, Assertion: failedAssertion(string(log))}
	t.Logf("gateway %+v, exit code %d", g, state.ExitCode)
	return g
}
