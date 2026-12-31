package lua_copyfrom_access_crashes_gateway

import (
	_ "embed"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const source, destination = "/tc-lua-source", "/tc-lua-destination"

// copySource logs each operation and the source object of a copy.
//
//go:embed copy_source.lua
var copySource []byte

// createBuckets creates the source and the destination of the copies. They go with the
// cluster: a crashed gateway cannot purge them.
func createBuckets(lab *harness.Lab) {
	lab.T.Helper()
	for _, bucket := range []string{source, destination} {
		harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket, nil, nil), http.StatusOK)
	}
}

func upload(lab *harness.Lab, name string) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, source+"/"+name, []byte("bytes"), nil), http.StatusOK)
}

// copyObject copies an object to the destination and reports whether that succeeded. It is no
// error if the gateway does not answer.
func copyObject(lab *harness.Lab, from, to string) bool {
	lab.T.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, http.MethodPut, lab.S3.Endpoint+destination+"/"+to, nil)
	if err != nil {
		lab.T.Fatal(err)
	}
	request.Header.Set("X-Amz-Copy-Source", source+"/"+from)
	harness.S3Sign(request, lab.S3, nil, time.Now(), "s3")
	response, err := lab.S3.HTTP.Do(request)
	if err != nil {
		lab.T.Logf("copy to %s: %v", to, err)
		return false
	}
	body, err := io.ReadAll(response.Body)
	err = errors.Join(err, response.Body.Close())
	lab.T.Logf("copy to %s: status %d %s, %v", to, response.StatusCode, harness.S3ErrorCode(body), err)
	return err == nil && response.StatusCode == http.StatusOK && harness.S3ErrorCode(body) == ""
}

// installScript installs copy_source.lua for one of the contexts of the gateway.
func installScript(lab *harness.Lab, context string) {
	lab.T.Helper()
	const path = "/tmp/copy_source.lua"
	if err := lab.Gateway.CopyToContainer(lab.Ctx, copySource, path, 0o644); err != nil {
		lab.T.Fatal(err)
	}
	harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "script", "put", "--infile", path, "--context", context)
}

// gatewayState is what the gateway showed after a request. Logged tells whether the script
// logged the message for the request. Crash is the report of the signal that ended the
// gateway, if its log has one.
type gatewayState struct {
	Running, Logged bool
	Crash           string
}

func (g gatewayState) hasSegmentationFault() bool {
	return strings.HasPrefix(g.Crash, "*** Caught signal (Segmentation fault) **")
}

// waitForMessage waits at most a minute until the gateway has logged the message from the
// script or has ended. radosgw is the first process of its container, so the container stops
// with it.
func waitForMessage(lab *harness.Lab, message string) gatewayState {
	lab.T.Helper()
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(time.Second) {
		state, err := lab.Gateway.State(lab.Ctx)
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
		g := gatewayState{Running: state.Running, Logged: strings.Contains(string(log), "Lua INFO: "+message), Crash: crashReport(string(log))}
		if !g.Running || g.Logged || time.Now().After(deadline) {
			lab.T.Logf("gateway running %t, script logged %q %t, crash report:\n%s", g.Running, message, g.Logged, g.Crash)
			return g
		}
	}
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

func requireCopied(t *testing.T, copied bool) {
	t.Helper()
	if !copied {
		t.Fatal("control not established: a copy without a script failed")
	}
}

func requireLogged(t *testing.T, g gatewayState) {
	t.Helper()
	if !g.Running || !g.Logged {
		t.Fatalf("control not established: the script did not run for an upload: %+v", g)
	}
}
