package opa_authorization_bucket_request_crash

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// opaServer is an HTTP server that takes the place of OPA, which the image does not have.
//
//go:embed opa_server.py
var opaServer []byte

// opaLog is the log of the OPA server in the container of the gateway.
const opaLog = "/tmp/opa.log"

// startOPA starts the OPA server next to the gateway and waits for its log.
func startOPA(lab *harness.Lab) {
	lab.T.Helper()
	const program = "/tmp/opa_server.py"
	if err := lab.Gateway.CopyToContainer(lab.Ctx, opaServer, program, 0o644); err != nil {
		lab.T.Fatal(err)
	}
	lab.ExecIn(lab.Gateway, "sh", "-c", "nohup python3 "+program+" "+opaLog+" >/tmp/opa.out 2>&1 &")
	_, err := harness.Poll(lab.Ctx, time.Minute, 10*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.Gateway, "cat", opaLog)
		return string(out), code == 0, err
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the OPA server: %v", err)
	}
}

// waitUntilAsked repeats a request, which must succeed, until the gateway has asked the OPA
// server about it.
func waitUntilAsked(lab *harness.Lab, method, uri string) {
	lab.T.Helper()
	seen, err := harness.Poll(lab.Ctx, time.Minute, 20*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		r, err := try(ctx, lab, method, uri)
		if err != nil {
			return "", false, err
		}
		if r.Status != http.StatusOK {
			return "", false, fmt.Errorf("%s %s has the answer %+v", method, uri, r)
		}
		_, out, err := harness.ExecCombined(ctx, lab.Gateway, "cat", opaLog)
		return string(out), hasRequest(string(out), method, uri), err
	})
	if err != nil {
		lab.T.Fatalf("control not established: the gateway did not ask the OPA server about %s %s: %v: %s", method, uri, err, seen.Value)
	}
}

// wasAsked reports whether the gateway, which must still run, has asked the OPA server about
// a request.
func wasAsked(lab *harness.Lab, method, uri string) bool {
	lab.T.Helper()
	log := lab.ExecIn(lab.Gateway, "cat", opaLog)
	lab.T.Logf("the OPA server was asked:\n%s", log)
	return hasRequest(log, method, uri)
}

// hasRequest reports whether log, the JSON lines of the OPA server, has a request.
func hasRequest(log, method, uri string) bool {
	for line := range strings.Lines(log) {
		var asked struct{ Method, URI string }
		if json.Unmarshal([]byte(line), &asked) == nil && asked.Method == method && asked.URI == uri {
			return true
		}
	}
	return false
}
