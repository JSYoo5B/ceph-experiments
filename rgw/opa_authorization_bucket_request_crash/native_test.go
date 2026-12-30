package opa_authorization_bucket_request_crash_test

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket, newBucket = "/tc-opa", "/tc-opa-new"
	object            = bucket + "/object"
	// asked is the log of the OPA server in the container of the gateway.
	asked = "/tmp/opa.log"
)

//go:embed opa_server.py
var opaServer []byte

// TestOPABucketRequest reports whether a request without an object crashes a
// gateway that asks an OPA server for authorization.
func TestOPABucketRequest(t *testing.T) {
	// Given a gateway that answers these requests without OPA, and that then
	// asks an OPA server, which allows everything, about a GET of an object.
	lab := harness.Start(t)
	// The buckets go with the cluster: a crashed gateway cannot purge them.
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket, nil, nil), http.StatusOK)
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, object, []byte("bytes"), nil), http.StatusOK)
	if r := send(t, lab, http.MethodGet, "/"); r.Status != http.StatusOK {
		t.Fatalf("control not established: the list of buckets without OPA: %+v", r)
	}
	startOPA(t, lab)
	enableOPA(t, lab)

	// When the user lists the buckets and, if the gateway survives this, creates
	// another one.
	list, create := send(t, lab, http.MethodGet, "/"), reply{Lost: true}
	if !list.Lost {
		create = send(t, lab, http.MethodPut, newBucket)
	}

	// Then an affected gateway crashes on the missing object, and a fixed one
	// asks the OPA server about both requests and answers them.
	g := readGateway(t, lab, create)
	if g.Running {
		log := lab.ExecIn(lab.Gateway, "cat", asked)
		t.Logf("the OPA server was asked:\n%s", log)
		g.Asked = wasAsked(log, http.MethodGet, "/") && wasAsked(log, http.MethodPut, newBucket)
	}
	lab.Report(judge(list, create, g))
}

// startOPA starts the OPA server next to the gateway and waits for its log.
func startOPA(t *testing.T, lab *harness.Lab) {
	t.Helper()
	const program = "/tmp/opa_server.py"
	if err := lab.Gateway.CopyToContainer(lab.Ctx, opaServer, program, 0o644); err != nil {
		t.Fatal(err)
	}
	lab.ExecIn(lab.Gateway, "sh", "-c", "nohup python3 "+program+" "+asked+" >/tmp/opa.out 2>&1 &")
	_, err := harness.Poll(lab.Ctx, time.Minute, 10*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.Gateway, "cat", asked)
		return string(out), code == 0, err
	})
	if err != nil {
		t.Fatalf("condition not established: the OPA server: %v", err)
	}
}

// enableOPA turns on the authorization and gets the object until the gateway
// has asked the OPA server about it.
func enableOPA(t *testing.T, lab *harness.Lab) {
	t.Helper()
	lab.Exec("ceph", "config", "set", "client.admin", "rgw_use_opa_authz", "true")
	seen, err := harness.Poll(lab.Ctx, time.Minute, 20*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		r, err := try(ctx, lab, http.MethodGet, object)
		if err != nil {
			return "", false, err
		}
		if r.Status != http.StatusOK {
			return "", false, fmt.Errorf("the object cannot be read: %+v", r)
		}
		_, out, err := harness.ExecCombined(ctx, lab.Gateway, "cat", asked)
		return string(out), wasAsked(string(out), http.MethodGet, object), err
	})
	if err != nil {
		t.Fatalf("control not established: the gateway did not ask the OPA server about an object: %v: %s", err, seen.Value)
	}
}

// send is try for a request that must end with an answer or a lost connection.
func send(t *testing.T, lab *harness.Lab, method, path string) reply {
	t.Helper()
	r, err := try(lab.Ctx, lab, method, path)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// try sends a signed request without a payload. Unlike harness.S3Do it returns
// a lost connection. The error is that of the context or of an answer that
// cannot be read.
func try(ctx context.Context, lab *harness.Lab, method, path string) (reply, error) {
	request, err := http.NewRequestWithContext(ctx, method, lab.S3.Endpoint+path, nil)
	if err != nil {
		return reply{}, err
	}
	harness.S3Sign(request, lab.S3, nil, time.Now(), "s3")
	response, err := lab.S3.HTTP.Do(request)
	if ctx.Err() != nil {
		if err == nil {
			_ = response.Body.Close()
		}
		return reply{}, fmt.Errorf("%s %s: %w", method, path, ctx.Err())
	}
	if err != nil {
		lab.T.Logf("%s %s: %v", method, path, err)
		return reply{Lost: true}, nil
	}
	body, err := io.ReadAll(response.Body)
	if err := errors.Join(err, response.Body.Close()); err != nil {
		return reply{}, fmt.Errorf("%s %s: %w", method, path, err)
	}
	r := reply{Status: response.StatusCode, Code: harness.S3ErrorCode(body)}
	lab.T.Logf("%s %s: %+v", method, path, r)
	return r, nil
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
