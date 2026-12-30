package website_root_without_bucket_crash_test

import (
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket = "/tc-site"
	// website is rgw_dns_s3website_name in setup.yaml.
	website = "website.test"
	page    = "<p>index</p>"
)

// TestWebsiteRootWithoutBucket reports whether a request to the website name
// itself, which names no bucket, crashes the gateway.
func TestWebsiteRootWithoutBucket(t *testing.T) {
	// Given a gateway with a website name that serves the index document of a
	// bucket and answers 404 for a bucket that does not exist.
	lab := harness.Start(t)
	// The bucket goes with the cluster: a crashed gateway cannot purge it.
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket, nil, nil), http.StatusOK)
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket+"/index.html", []byte(page),
		http.Header{"X-Amz-Acl": {"public-read"}}), http.StatusOK)
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket+"?website",
		[]byte("<WebsiteConfiguration><IndexDocument><Suffix>index.html</Suffix></IndexDocument></WebsiteConfiguration>"), nil), http.StatusOK)
	if r := get(t, lab, "tc-site."+website); r != served {
		t.Fatalf("control not established: the website of the bucket: %+v", r)
	}
	if r := get(t, lab, "tc-missing."+website); r.Status != http.StatusNotFound {
		t.Fatalf("control not established: the website of a missing bucket: %+v", r)
	}

	// When a request has the website name without a bucket as its host.
	r := get(t, lab, website)

	// Then an affected gateway crashes on the missing bucket, and a fixed one
	// answers with an error and keeps serving the website.
	lab.Report(judge(r, readGateway(t, lab, r), get(t, lab, "tc-site."+website)))
}

// get sends an anonymous GET / with host.
func get(t *testing.T, lab *harness.Lab, host string) reply {
	t.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, http.MethodGet, lab.S3.Endpoint+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Host = host
	response, err := lab.S3.HTTP.Do(request)
	if lab.Ctx.Err() != nil {
		t.Fatal(lab.Ctx.Err())
	}
	if err != nil {
		t.Logf("%s: %v", host, err)
		return reply{Lost: true}
	}
	body, err := io.ReadAll(response.Body)
	if err := errors.Join(err, response.Body.Close()); err != nil {
		t.Fatal(err)
	}
	r := reply{Status: response.StatusCode, Body: string(body)}
	t.Logf("%s: %+v", host, r)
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
