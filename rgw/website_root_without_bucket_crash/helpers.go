package website_root_without_bucket_crash

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const page = "<p>index</p>"

// createWebsite creates a bucket with a website configuration and an index document that
// everybody may read. The bucket goes with the cluster: a crashed gateway cannot purge it.
func createWebsite(lab *harness.Lab, bucket string) {
	lab.T.Helper()
	put := func(path, body string, headers http.Header) {
		lab.T.Helper()
		harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, path, []byte(body), headers), http.StatusOK)
	}
	put("/"+bucket, "", nil)
	put("/"+bucket+"/index.html", page, http.Header{"X-Amz-Acl": {"public-read"}})
	put("/"+bucket+"?website", "<WebsiteConfiguration><IndexDocument><Suffix>index.html</Suffix></IndexDocument></WebsiteConfiguration>", nil)
}

// reply is the answer to a request, or Lost if the connection ended without one.
type reply struct {
	Status int
	Body   string
	Lost   bool
}

// served is the answer with the index document.
var served = reply{Status: http.StatusOK, Body: page}

func (r reply) clientError() bool { return !r.Lost && r.Status >= 400 && r.Status <= 499 }

// get sends an anonymous GET / to the gateway with this host.
func get(lab *harness.Lab, host string) reply {
	lab.T.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, http.MethodGet, lab.S3.Endpoint+"/", nil)
	if err != nil {
		lab.T.Fatal(err)
	}
	request.Host = host
	response, err := lab.S3.HTTP.Do(request)
	if lab.Ctx.Err() != nil {
		lab.T.Fatal(lab.Ctx.Err())
	}
	if err != nil {
		lab.T.Logf("%s: %v", host, err)
		return reply{Lost: true}
	}
	body, err := io.ReadAll(response.Body)
	if err := errors.Join(err, response.Body.Close()); err != nil {
		lab.T.Fatal(err)
	}
	r := reply{Status: response.StatusCode, Body: string(body)}
	lab.T.Logf("%s: %+v", host, r)
	return r
}

func requireServed(t *testing.T, r reply) {
	t.Helper()
	if r != served {
		t.Fatalf("control not established: the website of the bucket: %+v", r)
	}
}

func requireStatus(t *testing.T, r reply, want int) {
	t.Helper()
	if r.Status != want {
		t.Fatalf("control not established: the website of a missing bucket: %+v, want the status %d", r, want)
	}
}

// gateway is what the gateway showed after the request.
type gateway struct {
	Running bool
	// Crash is the report of the signal that ended the gateway, if its log has one.
	Crash string
}

var running = gateway{Running: true}

func (g gateway) segfaulted() bool {
	return !g.Running && strings.HasPrefix(g.Crash, "*** Caught signal (Segmentation fault) **")
}

// readGateway reads the state and the log of the gateway. radosgw is the first process of its
// container, so the container stops with it. After a lost connection it gets a minute to write
// its report and end.
func readGateway(lab *harness.Lab, r reply) gateway {
	lab.T.Helper()
	state, err := lab.Gateway.State(lab.Ctx)
	for deadline := time.Now().Add(time.Minute); err == nil && r.Lost && state.Running && time.Now().Before(deadline); {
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
