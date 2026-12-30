package swift_static_website_index_crash_test

import (
	"bytes"
	cryptorand "crypto/rand"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
)

const (
	container = "/swift/v1/tc-site"
	index     = "index.html"
	page      = "<p>index</p>"
)

// TestSwiftWebsiteIndex reports whether an anonymous request for a container
// with an index page crashes the gateway.
func TestSwiftWebsiteIndex(t *testing.T) {
	// Given a container that everybody may read, with a page in it. The page is
	// served under its name, and the container without an index setting gets an
	// answer.
	lab := harness.Start(t)
	// The container goes with the cluster: a crashed gateway cannot purge it.
	token := login(t, lab)
	requireStored(t, send(t, lab, http.MethodPut, container, nil, http.Header{"X-Auth-Token": {token}, "X-Container-Read": {".r:*"}}))
	requireStored(t, send(t, lab, http.MethodPut, container+"/"+index, []byte(page), http.Header{"X-Auth-Token": {token}}))
	if r := send(t, lab, http.MethodGet, container+"/"+index, nil, nil); r != served {
		t.Fatalf("control not established: the page under its name: %+v", r)
	}
	if r := send(t, lab, http.MethodGet, container+"/", nil, nil); r.Lost || r.Status >= 500 {
		t.Fatalf("control not established: the container without an index setting: %+v", r)
	}

	// When the container gets an index setting and an anonymous request asks for
	// the container.
	requireStored(t, send(t, lab, http.MethodPost, container, nil, http.Header{"X-Auth-Token": {token}, "X-Container-Meta-Web-Index": {index}}))
	r := send(t, lab, http.MethodGet, container+"/", nil, nil)

	// Then an affected gateway crashes on the page without a container, and a
	// fixed one serves the page.
	lab.Report(judge(r, readGateway(t, lab, r), send(t, lab, http.MethodGet, container+"/"+index, nil, nil)))
}

// login creates a Swift user and returns a token for it.
func login(t *testing.T, lab *harness.Lab) string {
	t.Helper()
	const user = "tc-swift"
	if _, err := lab.Gateway.CreateUser(lab.Ctx, rgw.UserConfig{ID: user, DisplayName: "website owner"}); err != nil {
		t.Fatal(err)
	}
	key := cryptorand.Text()
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "subuser", "create", "--uid", user, "--subuser", user+":swift", "--access", "full", "--key-type", "swift", "--secret-key", key)
	request, err := http.NewRequestWithContext(lab.Ctx, http.MethodGet, lab.S3.Endpoint+"/auth/1.0", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Auth-User", user+":swift")
	request.Header.Set("X-Auth-Key", key)
	auth := harness.HTTPDo(t, lab.S3.HTTP, request)
	token := auth.Headers.Get("X-Auth-Token")
	if auth.Code/100 != 2 || token == "" {
		t.Fatalf("condition not established: Swift authentication answered %d without a token", auth.Code)
	}
	return token
}

func requireStored(t *testing.T, r reply) {
	t.Helper()
	if r.Lost || r.Status/100 != 2 {
		t.Fatalf("condition not established: %+v", r)
	}
}

// send sends a request, which is anonymous without a token in headers. Unlike
// harness.HTTPDo it returns a lost connection.
func send(t *testing.T, lab *harness.Lab, method, path string, payload []byte, headers http.Header) reply {
	t.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, method, lab.S3.Endpoint+path, bytes.NewReader(payload))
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
		t.Logf("%s %s: %v", method, path, err)
		return reply{Lost: true}
	}
	body, err := io.ReadAll(response.Body)
	if err := errors.Join(err, response.Body.Close()); err != nil {
		t.Fatal(err)
	}
	r := reply{Status: response.StatusCode, Body: string(body)}
	t.Logf("%s %s: %+v", method, path, r)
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
