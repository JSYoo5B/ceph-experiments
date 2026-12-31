package swift_static_website_index_crash

import (
	cryptorand "crypto/rand"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
)

const page = "<p>index</p>"

// reply is the answer to a request, or Lost if the connection ended without
// one.
type reply struct {
	Status int
	Body   string
	Lost   bool
}

// served is the answer with the page.
var served = reply{Status: http.StatusOK, Body: page}

// swiftUser is a Swift user with a token.
type swiftUser struct {
	lab   *harness.Lab
	token string
}

// login creates a Swift user and gets a token for it.
func login(lab *harness.Lab) swiftUser {
	lab.T.Helper()
	const user = "tc-swift"
	if _, err := lab.Gateway.CreateUser(lab.Ctx, rgw.UserConfig{ID: user, DisplayName: "website owner"}); err != nil {
		lab.T.Fatal(err)
	}
	key := cryptorand.Text()
	harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "subuser", "create", "--uid", user, "--subuser", user+":swift", "--access", "full", "--key-type", "swift", "--secret-key", key)
	request, err := http.NewRequestWithContext(lab.Ctx, http.MethodGet, lab.S3.Endpoint+"/auth/1.0", nil)
	if err != nil {
		lab.T.Fatal(err)
	}
	request.Header.Set("X-Auth-User", user+":swift")
	request.Header.Set("X-Auth-Key", key)
	auth := harness.HTTPDo(lab.T, lab.S3.HTTP, request)
	token := auth.Headers.Get("X-Auth-Token")
	if auth.Code/100 != 2 || token == "" {
		lab.T.Fatalf("condition not established: Swift authentication answered %d without a token", auth.Code)
	}
	return swiftUser{lab: lab, token: token}
}

// store creates or changes a container or an object, which must succeed. The container goes
// with the cluster: a crashed gateway cannot purge it.
func (u swiftUser) store(method, path, body string, headers http.Header) {
	u.lab.T.Helper()
	signed := http.Header{"X-Auth-Token": {u.token}}
	for name, values := range headers {
		signed[name] = values
	}
	if r := send(u.lab, method, path, body, signed); r.Lost || r.Status/100 != 2 {
		u.lab.T.Fatalf("condition not established: %s %s: %+v", method, path, r)
	}
}

// get sends an anonymous GET.
func get(lab *harness.Lab, path string) reply {
	lab.T.Helper()
	return send(lab, http.MethodGet, path, "", nil)
}

// send sends a request of the Swift API. Unlike harness.HTTPDo it returns a lost connection.
func send(lab *harness.Lab, method, path, body string, headers http.Header) reply {
	lab.T.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, method, lab.S3.Endpoint+"/swift/v1"+path, strings.NewReader(body))
	if err != nil {
		lab.T.Fatal(err)
	}
	for name, values := range headers {
		request.Header[name] = values
	}
	response, err := lab.S3.HTTP.Do(request)
	if lab.Ctx.Err() != nil {
		lab.T.Fatal(lab.Ctx.Err())
	}
	if err != nil {
		lab.T.Logf("%s %s: %v", method, path, err)
		return reply{Lost: true}
	}
	answer, err := io.ReadAll(response.Body)
	if err := errors.Join(err, response.Body.Close()); err != nil {
		lab.T.Fatal(err)
	}
	r := reply{Status: response.StatusCode, Body: string(answer)}
	lab.T.Logf("%s %s: %+v", method, path, r)
	return r
}

func requireServed(t *testing.T, r reply) {
	t.Helper()
	if r != served {
		t.Fatalf("control not established: the page under its name: %+v", r)
	}
}

func requireAnswered(t *testing.T, r reply) {
	t.Helper()
	if r.Lost || r.Status >= 500 {
		t.Fatalf("control not established: the container without an index setting: %+v", r)
	}
}
