package zonegroup_redirect_endpoint

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// zonegroup is a site with a client for its gateway.
type zonegroup struct {
	site
	s3 harness.S3Client
}

// waitForUser waits until the gateway accepts the user's key. The user is created in the
// master zonegroup and reaches the other one through metadata sync.
func (z zonegroup) waitForUser(lab *harness.Lab) {
	lab.T.Helper()
	seen, err := harness.Poll(lab.Ctx, 5*time.Minute, 20*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		response, body, err := z.do(ctx, http.MethodGet, "/", nil)
		if err != nil {
			return err.Error(), false, nil
		}
		return harness.S3ErrorCode(body), response.StatusCode == http.StatusOK, nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the zonegroup %s does not accept the user's key (last answer %q): %v", z.Name, seen.Value, err)
	}
}

// createBucketWithObject creates the bucket with the object "object" in the zonegroup, which
// must serve the object.
func (z zonegroup) createBucketWithObject(lab *harness.Lab, bucket string) {
	lab.T.Helper()
	payload := []byte("stored in the zonegroup that holds the bucket\n")
	z.must(lab, http.MethodPut, "/"+bucket, nil)
	z.must(lab, http.MethodPut, "/"+bucket+"/object", payload)
	if got := z.must(lab, http.MethodGet, "/"+bucket+"/object", nil); !bytes.Equal(got, payload) {
		lab.T.Fatalf("condition not established: the zonegroup %s does not serve the object of its bucket %s", z.Name, bucket)
	}
}

// waitForLocation waits until the gateway names the owner as the location of the bucket. GET
// ?location is not redirected.
func (z zonegroup) waitForLocation(lab *harness.Lab, bucket string, owner zonegroup) {
	lab.T.Helper()
	seen, err := harness.Poll(lab.Ctx, 5*time.Minute, 20*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		response, body, err := z.do(ctx, http.MethodGet, "/"+bucket+"?location", nil)
		if err != nil || response.StatusCode != http.StatusOK {
			return harness.S3ErrorCode(body), false, nil
		}
		location, err := parseLocationConstraint(body)
		return location, err == nil && location == owner.APIName, nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the zonegroup %s does not name %s as the location of %s (last answer %q): %v", z.Name, owner.APIName, bucket, seen.Value, err)
	}
}

// requireNoSuchBucket requires that the gateway does not redirect a request for a bucket that
// does not exist.
func (z zonegroup) requireNoSuchBucket(lab *harness.Lab, bucket string) {
	lab.T.Helper()
	response, body, err := z.do(lab.Ctx, http.MethodGet, "/"+bucket+"/object", nil)
	if err != nil || response.StatusCode != http.StatusNotFound || harness.S3ErrorCode(body) != "NoSuchBucket" || len(response.Header.Values("Location")) != 0 {
		lab.T.Fatalf("control not established: the zonegroup %s does not answer 404 NoSuchBucket without a Location for a bucket that does not exist: %v %v", z.Name, response, err)
	}
}

// redirectTarget sends a GET to the gateway for a bucket of the owner and returns to which of
// the two the answer redirects. Any other answer fails the test.
func (z zonegroup) redirectTarget(lab *harness.Lab, owner zonegroup, uri string) string {
	lab.T.Helper()
	response, body, err := z.do(lab.Ctx, http.MethodGet, uri, nil)
	if err != nil {
		lab.T.Fatalf("zonegroup %s GET %s: %v", z.Name, uri, err)
	}
	answer := redirectAnswer{Status: response.StatusCode, Locations: response.Header.Values("Location")}
	lab.T.Logf("the zonegroup %s answers GET %s with %d to %q, body %q", z.Name, uri, answer.Status, answer.Locations, body[:min(len(body), 512)])
	target, err := classifyRedirect(answer, owner.site, z.site, uri)
	if err != nil {
		lab.T.Fatal(err)
	}
	return target
}

// do sends one signed request to the gateway and does not end the test, so that a wait can
// use it.
func (z zonegroup) do(ctx context.Context, method, uri string, payload []byte) (*http.Response, []byte, error) {
	request, err := http.NewRequestWithContext(ctx, method, z.s3.Endpoint+uri, bytes.NewReader(payload))
	if err != nil {
		return nil, nil, err
	}
	harness.S3Sign(request, z.s3, payload, time.Now().UTC(), "s3")
	response, err := z.s3.HTTP.Do(request)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	return response, body, err
}

// must sends a request that has to succeed and returns the body of the answer.
func (z zonegroup) must(lab *harness.Lab, method, uri string, payload []byte) []byte {
	lab.T.Helper()
	response, body, err := z.do(lab.Ctx, method, uri, payload)
	if err != nil || response.StatusCode != http.StatusOK {
		status := 0
		if response != nil {
			status = response.StatusCode
		}
		lab.T.Fatalf("condition not established: zonegroup %s %s %s: status %d, code %q, error %v", z.Name, method, uri, status, harness.S3ErrorCode(body), err)
	}
	return body
}

// parseLocationConstraint reads the body of a GET ?location answer: the API name of the
// zonegroup that holds the bucket.
func parseLocationConstraint(body []byte) (string, error) {
	var raw struct {
		XMLName xml.Name `xml:"LocationConstraint"`
		Name    string   `xml:",chardata"`
	}
	if err := xml.Unmarshal(body, &raw); err != nil {
		return "", fmt.Errorf("bucket location: %w", err)
	}
	return strings.TrimSpace(raw.Name), nil
}

// The targets of a redirect: the zonegroup with the bucket, or the one whose gateway was
// asked.
const (
	targetOwner    = "owner"
	targetReceiver = "receiver"
)

// all tells whether every redirect has the target.
func all(targets []string, target string) bool {
	for _, t := range targets {
		if t != target {
			return false
		}
	}
	return len(targets) > 0
}

// redirectAnswer is the answer of a gateway to a request for a bucket of another zonegroup:
// the status and the Location headers.
type redirectAnswer struct {
	Status    int
	Locations []string
}

// classifyRedirect returns the target of the answer that the gateway of receiver gave to the
// request with this path and query.
//
// The answer must be a 301 with exactly one Location. The gateway builds it from the endpoint
// of one zonegroup and the path and query of the request, so the whole Location is compared.
// The endpoints of the two zonegroups are known to differ (advertisedSites).
func classifyRedirect(answer redirectAnswer, owner, receiver site, uri string) (string, error) {
	if answer.Status != http.StatusMovedPermanently {
		return "", fmt.Errorf("condition not established: the gateway of %s answered %d to %s, not 301", receiver.Name, answer.Status, uri)
	}
	if len(answer.Locations) != 1 {
		return "", fmt.Errorf("another state: the redirect of %s has %d Location headers, want one: %q", uri, len(answer.Locations), answer.Locations)
	}
	switch answer.Locations[0] {
	case redirectBase(owner.Endpoint) + uri:
		return targetOwner, nil
	case redirectBase(receiver.Endpoint) + uri:
		return targetReceiver, nil
	}
	return "", fmt.Errorf("another state: the Location %q of %s is neither the endpoint of the owner %s nor of the receiver %s followed by the request", answer.Locations[0], uri, owner.Endpoint, receiver.Endpoint)
}
