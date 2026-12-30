package lua_copyfrom_access_crashes_gateway_test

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

// TestLuaCopyFrom reports whether a Lua script that reads the source of a copy
// crashes the gateway.
func TestLuaCopyFrom(t *testing.T) {
	// Given a gateway that copies an object without a script, and a script that
	// runs after each request.
	lab := harness.Start(t)
	// The buckets go with the cluster: a crashed gateway cannot purge them.
	for _, bucket := range []string{source, destination} {
		harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket, nil, nil), http.StatusOK)
	}
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, source+"/original", []byte("bytes"), nil), http.StatusOK)
	if !copyObject(t, lab, "/without-script") {
		t.Fatal("control not established: a copy without a script failed")
	}
	installScript(t, lab)
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, source+"/other", []byte("bytes"), nil), http.StatusOK)
	if g := readGateway(t, lab, "tc operation put_obj"); !g.Running || !g.Logged {
		t.Fatalf("control not established: the script did not run for a PUT: %+v", g)
	}

	// When an object is copied, so that the script reads Request.CopyFrom.
	copied := copyObject(t, lab, "/with-script")

	// Then an affected gateway crashes on a table without its request, and a
	// fixed one copies the object and the script logs the name of the source.
	lab.Report(judge(copied, readGateway(t, lab, "tc copied from original")))
}

// copyObject copies the original object to key and reports whether that
// succeeded.
func copyObject(t *testing.T, lab *harness.Lab, key string) bool {
	t.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, http.MethodPut, lab.S3.Endpoint+destination+key, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Amz-Copy-Source", source+"/original")
	harness.S3Sign(request, lab.S3, nil, time.Now(), "s3")
	response, err := lab.S3.HTTP.Do(request)
	if err != nil {
		t.Logf("copy to %s: %v", key, err)
		return false
	}
	body, err := io.ReadAll(response.Body)
	err = errors.Join(err, response.Body.Close())
	t.Logf("copy to %s: status %d %s, %v", key, response.StatusCode, harness.S3ErrorCode(body), err)
	return err == nil && response.StatusCode == http.StatusOK && harness.S3ErrorCode(body) == ""
}

func installScript(t *testing.T, lab *harness.Lab) {
	t.Helper()
	const path = "/tmp/copy_source.lua"
	if err := lab.Gateway.CopyToContainer(lab.Ctx, copySource, path, 0o644); err != nil {
		t.Fatal(err)
	}
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "script", "put", "--infile", path, "--context", "postRequest")
}

// readGateway waits at most a minute until the gateway has logged message from
// the script or has ended. radosgw is the first process of its container, so the
// container stops with it.
func readGateway(t *testing.T, lab *harness.Lab, message string) gateway {
	t.Helper()
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(time.Second) {
		state, err := lab.Gateway.State(lab.Ctx)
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
		g := gateway{Running: state.Running, Logged: strings.Contains(string(log), "Lua INFO: "+message), Crash: crashReport(string(log))}
		if !g.Running || g.Logged || time.Now().After(deadline) {
			t.Logf("gateway running %t, script logged %q %t, crash report:\n%s", g.Running, message, g.Logged, g.Crash)
			return g
		}
	}
}
