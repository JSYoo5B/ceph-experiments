package opa_authorization_bucket_request_crash

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// reply is the answer to a request, or Lost if there was none.
type reply struct {
	Status int
	Code   string
	Lost   bool
}

// put stores a bucket or an object. They go with the cluster, because a crashed gateway
// cannot remove them.
func put(lab *harness.Lab, path, data string) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, path, []byte(data), nil), http.StatusOK)
}

// send sends a request that must end with an answer or a lost connection.
func send(lab *harness.Lab, method, path string) reply {
	lab.T.Helper()
	r, err := try(lab.Ctx, lab, method, path)
	if err != nil {
		lab.T.Fatal(err)
	}
	return r
}

// try sends a signed request without a payload. Unlike harness.S3Do it returns a lost connection. The error is
// that of the context or of an answer that cannot be read.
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

func requireStatus(t *testing.T, r reply, status int) {
	t.Helper()
	if r.Lost || r.Status != status {
		t.Fatalf("control not established: the answer without OPA is %+v, want the status %d", r, status)
	}
}

// gateway is what the gateway shows after the requests.
type gateway struct {
	Running bool
	// Crash is the report of the signal that ended the gateway, if its log has one.
	Crash string
}

func (g gateway) healthy() bool { return g.Running && g.Crash == "" }

func (g gateway) segfaulted() bool {
	return !g.Running && strings.HasPrefix(g.Crash, "*** Caught signal (Segmentation fault) **")
}

// readGateway reads the state and the log of the gateway after its last answer. radosgw is
// the first process of its container, so the container stops with it. After a lost
// connection it gets a minute to write its report and end.
func readGateway(lab *harness.Lab, last reply) gateway {
	lab.T.Helper()
	state, err := lab.Gateway.State(lab.Ctx)
	for deadline := time.Now().Add(time.Minute); err == nil && last.Lost && state.Running && time.Now().Before(deadline); {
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
	g := gateway{Running: state.Running, Crash: crashReport(string(log))}
	lab.T.Logf("gateway running %t, exit code %d, crash report:\n%s", g.Running, state.ExitCode, g.Crash)
	return g
}

// crashReport returns the report of the signal handler of the daemon with its backtrace. It
// is empty without one.
func crashReport(log string) string {
	_, report, found := strings.Cut(log, "*** Caught signal ")
	if !found {
		return ""
	}
	report, _, _ = strings.Cut(report, " NOTE: ")
	return "*** Caught signal " + report
}
