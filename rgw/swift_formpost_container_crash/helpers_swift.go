package swift_formpost_container_crash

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
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	// account is the tenant and the name of the owner. A form has no token, so the gateway
	// looks for the container in the tenant with the name of the account.
	account   = "tcform"
	owner     = account + "$" + account
	container = "/swift/v1/AUTH_" + account + "/tc-form"
)

// reply is the answer to a request, or Lost if the connection ended without one.
type reply struct {
	Status int
	Body   string
	Lost   bool
}

func (r reply) accepted() bool { return r.Status/100 == 2 }
func (r reply) refused() bool  { return r.Status/100 == 4 }

// has reports whether r is the list of a container with the object, and lacks whether it is
// one without it.
func (r reply) has(name string) bool {
	return r.Status == http.StatusOK && slices.Contains(strings.Split(r.Body, "\n"), name)
}

func (r reply) lacks(name string) bool { return r.Status == http.StatusOK && !r.has(name) }

func requireAccepted(t *testing.T, r reply) {
	t.Helper()
	if !r.accepted() {
		t.Fatalf("control not established: a form with a prefix: %+v", r)
	}
}

func requireListed(t *testing.T, r reply, name string) {
	t.Helper()
	if !r.has(name) {
		t.Fatalf("control not established: the container does not list %s: %+v", name, r)
	}
}

// swiftUser is the owner of the container with a token and the key that signs its forms.
type swiftUser struct{ token, signingKey string }

// createSwiftUser creates the owner with a Swift subuser and logs in.
func createSwiftUser(lab *harness.Lab) swiftUser {
	lab.T.Helper()
	user, password := swiftUser{signingKey: cryptorand.Text()}, cryptorand.Text()
	harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "user", "create", "--uid", owner, "--display-name", "form owner", "--temp-url-key", user.signingKey)
	harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "subuser", "create", "--uid", owner, "--subuser", owner+":swift", "--access", "full", "--key-type", "swift", "--secret-key", password)
	request, err := http.NewRequestWithContext(lab.Ctx, http.MethodGet, lab.S3.Endpoint+"/auth/1.0", nil)
	if err != nil {
		lab.T.Fatal(err)
	}
	request.Header.Set("X-Auth-User", owner+":swift")
	request.Header.Set("X-Auth-Key", password)
	auth := harness.HTTPDo(lab.T, lab.S3.HTTP, request)
	user.token = auth.Headers.Get("X-Auth-Token")
	if auth.Code/100 != 2 || user.token == "" {
		lab.T.Fatalf("condition not established: Swift authentication answered %d without a token", auth.Code)
	}
	return user
}

// createContainer creates a container that goes with the cluster, because a crashed gateway
// cannot purge it.
func createContainer(lab *harness.Lab, user swiftUser, path string) {
	lab.T.Helper()
	if r := send(lab, http.MethodPut, path, nil, http.Header{"X-Auth-Token": {user.token}}); r.Status/100 != 2 {
		lab.T.Fatalf("condition not established: create the container: %+v", r)
	}
}

func listContainer(lab *harness.Lab, user swiftUser, path string) reply {
	lab.T.Helper()
	return send(lab, http.MethodGet, path, nil, http.Header{"X-Auth-Token": {user.token}})
}

// postForm sends a form with one file to path. The form is signed for this path and has no
// token.
func postForm(lab *harness.Lab, user swiftUser, path, fileName string) reply {
	lab.T.Helper()
	const maxSize, maxCount = "1024", "1"
	expires := fmt.Sprint(time.Now().Add(time.Hour).Unix())
	mac := hmac.New(sha1.New, []byte(user.signingKey))
	// The empty line is the URL to go to after the upload.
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
			lab.T.Fatal(err)
		}
	}
	file, err := form.CreateFormFile("file1", fileName)
	if err != nil {
		lab.T.Fatal(err)
	}
	if _, err := file.Write([]byte("bytes of the form")); err != nil {
		lab.T.Fatal(err)
	}
	if err := form.Close(); err != nil {
		lab.T.Fatal(err)
	}
	return send(lab, http.MethodPost, path, body.Bytes(), http.Header{"Content-Type": {form.FormDataContentType()}})
}

// send sends a request. Unlike harness.HTTPDo it returns a lost connection.
func send(lab *harness.Lab, method, path string, payload []byte, headers http.Header) reply {
	lab.T.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, method, lab.S3.Endpoint+path, bytes.NewReader(payload))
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
	body, err := io.ReadAll(response.Body)
	if err := errors.Join(err, response.Body.Close()); err != nil {
		lab.T.Fatal(err)
	}
	r := reply{Status: response.StatusCode, Body: string(body)}
	lab.T.Logf("%s %s: %+v", method, path, r)
	return r
}
