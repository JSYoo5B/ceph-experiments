package swift_formpost_container_crash_test

import (
	"bytes"
	"crypto/hmac"
	cryptorand "crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	// account is the tenant and the name of the owner. Without a token the
	// gateway looks for the container in the tenant with the name of the account.
	account   = "tcform"
	owner     = account + "$" + account
	container = "/swift/v1/AUTH_" + account + "/tc-form"
	fileName  = "file"
)

// TestSwiftFormPostContainer reports whether a Swift form upload to a container
// without an object prefix crashes the gateway.
func TestSwiftFormPostContainer(t *testing.T) {
	// Given a container that takes a signed form when its URL has a prefix.
	lab := harness.Start(t)
	// The container goes with the cluster: a crashed gateway cannot purge it.
	c := newSwiftUser(t, lab)
	if r := c.send(t, http.MethodPut, container, nil, c.token()); r.Lost || r.Status/100 != 2 {
		t.Fatalf("condition not established: create the container: %+v", r)
	}
	if r := c.post(t, container+"/prefix-"); r.Lost || r.Status/100 != 2 {
		t.Fatalf("control not established: a form with a prefix: %+v", r)
	}
	if r := c.send(t, http.MethodGet, container, nil, c.token()); !r.lists("prefix-" + fileName) {
		t.Fatalf("control not established: the file of the form with a prefix: %+v", r)
	}

	// When the same form is signed for and sent to the container itself.
	r := c.post(t, container)

	// Then an affected gateway crashes on the missing object name, and a fixed
	// one uploads the file under its name or refuses the form.
	lab.Report(judge(r, readGateway(t, lab, r), c.send(t, http.MethodGet, container, nil, c.token())))
}

// swiftUser is the owner of the container with a token and the key that signs
// its forms.
type swiftUser struct {
	lab             *harness.Lab
	authToken, sign string
}

// newSwiftUser creates the owner with a Swift subuser and logs in.
func newSwiftUser(t *testing.T, lab *harness.Lab) swiftUser {
	t.Helper()
	c := swiftUser{lab: lab, sign: cryptorand.Text()}
	key := cryptorand.Text()
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "user", "create", "--uid", owner, "--display-name", "form owner", "--temp-url-key", c.sign)
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "subuser", "create", "--uid", owner, "--subuser", owner+":swift", "--access", "full", "--key-type", "swift", "--secret-key", key)
	request, err := http.NewRequestWithContext(lab.Ctx, http.MethodGet, lab.S3.Endpoint+"/auth/1.0", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Auth-User", owner+":swift")
	request.Header.Set("X-Auth-Key", key)
	auth := harness.HTTPDo(t, lab.S3.HTTP, request)
	c.authToken = auth.Headers.Get("X-Auth-Token")
	if auth.Code/100 != 2 || c.authToken == "" {
		t.Fatalf("condition not established: Swift authentication answered %d without a token", auth.Code)
	}
	return c
}

func (c swiftUser) token() http.Header { return http.Header{"X-Auth-Token": {c.authToken}} }

// post sends a form with one file to path. The form is signed for this path and
// has no token.
func (c swiftUser) post(t *testing.T, path string) reply {
	t.Helper()
	const maxSize, maxCount = "1024", "1"
	expires := fmt.Sprint(time.Now().Add(time.Hour).Unix())
	mac := hmac.New(sha1.New, []byte(c.sign))
	fmt.Fprintf(mac, "%s\n%s\n%s\n%s\n%s", path, "", maxSize, maxCount, expires)

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for _, field := range [][2]string{
		{"max_file_size", maxSize},
		{"max_file_count", maxCount},
		{"expires", expires},
		{"signature", hex.EncodeToString(mac.Sum(nil))},
	} {
		if err := form.WriteField(field[0], field[1]); err != nil {
			t.Fatal(err)
		}
	}
	file, err := form.CreateFormFile("file1", fileName)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte("bytes of the form")); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	return c.send(t, http.MethodPost, path, body.Bytes(), http.Header{"Content-Type": {form.FormDataContentType()}})
}

// send sends a request. Unlike harness.HTTPDo it returns a lost connection.
func (c swiftUser) send(t *testing.T, method, path string, payload []byte, headers http.Header) reply {
	t.Helper()
	request, err := http.NewRequestWithContext(c.lab.Ctx, method, c.lab.S3.Endpoint+path, bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	for name, values := range headers {
		request.Header[name] = values
	}
	response, err := c.lab.S3.HTTP.Do(request)
	if c.lab.Ctx.Err() != nil {
		t.Fatal(c.lab.Ctx.Err())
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
