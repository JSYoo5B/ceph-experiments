package tag_missing_role_segfault

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const trustPolicy = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"AWS":["arn:aws:iam:::user/nobody"]},"Action":["sts:AssumeRole"]}]}`

// createUser creates a user with options of radosgw-admin and returns a client with its
// credentials.
func createUser(lab *harness.Lab, uid string, options ...string) harness.S3Client {
	lab.T.Helper()
	document := harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, append([]string{"user", "create", "--uid", uid, "--display-name", uid}, options...)...)
	var user struct {
		Keys []struct {
			AccessKey string `json:"access_key"`
			SecretKey string `json:"secret_key"`
		} `json:"keys"`
	}
	// The document has credentials, so it is not printed.
	if err := json.Unmarshal(document, &user); err != nil || len(user.Keys) != 1 {
		lab.T.Fatalf("%s has %d key pairs (%v)", uid, len(user.Keys), err)
	}
	client := lab.S3
	client.AccessKey, client.SecretKey = user.Keys[0].AccessKey, user.Keys[0].SecretKey
	return client
}

func createRole(lab *harness.Lab, client harness.S3Client, name string) {
	lab.T.Helper()
	if r := send(lab, client, url.Values{
		"Action": {"CreateRole"}, "RoleName": {name}, "AssumeRolePolicyDocument": {trustPolicy},
	}); r.Status != http.StatusOK {
		lab.T.Fatalf("role %s was not created: %+v", name, r)
	}
}

func tagRole(lab *harness.Lab, client harness.S3Client, name string) reply {
	lab.T.Helper()
	return send(lab, client, url.Values{
		"Action": {"TagRole"}, "RoleName": {name}, "Tags.member.1.Key": {"team"}, "Tags.member.1.Value": {"storage"},
	})
}

// reply is the answer to a request, or Lost if the connection ended without one.
type reply struct {
	Status int
	Code   string
	Lost   bool
}

var (
	tagged     = reply{Status: http.StatusOK}
	noSuchRole = reply{Status: http.StatusNotFound, Code: "NoSuchEntity"}
)

// send sends a signed request to the IAM API. Unlike harness.S3Do it returns a lost
// connection.
func send(lab *harness.Lab, client harness.S3Client, parameters url.Values) reply {
	lab.T.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, http.MethodPost, client.Endpoint+"/?"+parameters.Encode(), nil)
	if err != nil {
		lab.T.Fatal(err)
	}
	harness.S3Sign(request, client, nil, time.Now(), "iam")
	response, err := client.HTTP.Do(request)
	if lab.Ctx.Err() != nil {
		lab.T.Fatal(lab.Ctx.Err())
	}
	if err != nil {
		lab.T.Logf("%s: %v", parameters.Get("Action"), err)
		return reply{Lost: true}
	}
	body, err := io.ReadAll(response.Body)
	if err := errors.Join(err, response.Body.Close()); err != nil {
		lab.T.Fatal(err)
	}
	r := reply{Status: response.StatusCode, Code: harness.S3ErrorCode(body)}
	lab.T.Logf("%s %s: %+v", parameters.Get("Action"), parameters.Get("RoleName"), r)
	return r
}

// gatewayState is what the gateway showed after a request. Crash is the report of the signal
// that ended it, if its log has one.
type gatewayState struct {
	Running bool
	Crash   string
}

func (g gatewayState) hasSegmentationFault() bool {
	return strings.HasPrefix(g.Crash, "*** Caught signal (Segmentation fault) **")
}

// readGateway reads the state and the log of the gateway. radosgw is the first process of its
// container, so the container stops with it. After a lost connection it gets a minute to write
// its report and end.
func readGateway(lab *harness.Lab, lostConnection bool) gatewayState {
	lab.T.Helper()
	state, err := lab.Gateway.State(lab.Ctx)
	for deadline := time.Now().Add(time.Minute); err == nil && lostConnection && state.Running && time.Now().Before(deadline); {
		time.Sleep(time.Second)
		state, err = lab.Gateway.State(lab.Ctx)
	}
	if err != nil {
		lab.T.Fatal(err)
	}
	logs, err := lab.Gateway.Logs(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	log, err := io.ReadAll(logs)
	if err := errors.Join(err, logs.Close()); err != nil {
		lab.T.Fatal(err)
	}
	g := gatewayState{Running: state.Running, Crash: crashReport(string(log))}
	lab.T.Logf("gateway running %t, exit code %d, crash report:\n%s", g.Running, state.ExitCode, g.Crash)
	return g
}

// crashReport returns the report of the signal handler of the daemon with its backtrace. It is
// empty without one.
func crashReport(log string) string {
	_, report, found := strings.Cut(log, "*** Caught signal ")
	if !found {
		return ""
	}
	report, _, _ = strings.Cut(report, " NOTE: ")
	return "*** Caught signal " + report
}

func requireTagged(t *testing.T, r reply) {
	t.Helper()
	if r != tagged {
		t.Fatalf("control not established: the administrator cannot tag an existing role: %+v", r)
	}
}

func requireNoSuchRole(t *testing.T, r reply) {
	t.Helper()
	if r != noSuchRole {
		t.Fatalf("control not established: a user without the admin flag got %+v for a missing role", r)
	}
}
