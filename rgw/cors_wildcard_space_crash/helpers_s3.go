package cors_wildcard_space_crash

import (
	"encoding/xml"
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket = "/tc-cors"
	object = bucket + "/object"
)

// reply is the answer to a request, or Lost if the connection ended without
// one.
type reply struct {
	Status int
	// AllowOrigin is the origin that a preflight request allows.
	AllowOrigin string
	Lost        bool
}

// createPublicObject creates the bucket and the object. They go with the cluster: a crashed
// gateway cannot purge them.
func createPublicObject(lab *harness.Lab) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket, nil, nil), http.StatusOK)
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, object, []byte("object"),
		http.Header{"X-Amz-Acl": {"public-read"}}), http.StatusOK)
}

// allowOrigin replaces the CORS rules of the bucket with one for GET requests
// from origin, and requires that the gateway stored it as it is.
func allowOrigin(lab *harness.Lab, origin string) {
	lab.T.Helper()
	rule := "<CORSConfiguration><CORSRule><AllowedMethod>GET</AllowedMethod><AllowedOrigin>" + origin + "</AllowedOrigin></CORSRule></CORSConfiguration>"
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket+"?cors", []byte(rule), nil), http.StatusOK)
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, bucket+"?cors", nil, nil)
	harness.S3Require(lab.T, r, http.StatusOK)
	if got := storedOrigin(r.Body); got != origin {
		lab.T.Fatalf("condition not established: the rule has the origin %q, want %q", got, origin)
	}
}

// storedOrigin returns the only origin in a CORS document.
func storedOrigin(document []byte) string {
	var cors struct {
		Rules []struct {
			Origins []string `xml:"AllowedOrigin"`
		} `xml:"CORSRule"`
	}
	if xml.Unmarshal(document, &cors) != nil || len(cors.Rules) != 1 || len(cors.Rules[0].Origins) != 1 {
		return ""
	}
	return cors.Rules[0].Origins[0]
}

// sendPreflight asks whether a page of origin may get the object.
func sendPreflight(lab *harness.Lab, origin string) reply {
	lab.T.Helper()
	return send(lab, http.MethodOptions, http.Header{"Origin": {origin}, "Access-Control-Request-Method": {http.MethodGet}})
}

// get gets the object without an origin.
func get(lab *harness.Lab) reply {
	lab.T.Helper()
	return send(lab, http.MethodGet, nil)
}

// send sends an anonymous request for the object.
func send(lab *harness.Lab, method string, headers http.Header) reply {
	lab.T.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, method, lab.S3.Endpoint+object, nil)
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
		lab.T.Logf("%s: %v", method, err)
		return reply{Lost: true}
	}
	if err := response.Body.Close(); err != nil {
		lab.T.Fatal(err)
	}
	r := reply{Status: response.StatusCode, AllowOrigin: response.Header.Get("Access-Control-Allow-Origin")}
	lab.T.Logf("%s: %+v", method, r)
	return r
}

func requireAllowed(t *testing.T, r reply) {
	t.Helper()
	if r.Status != http.StatusOK || r.AllowOrigin == "" {
		t.Fatalf("control not established: a preflight request for an allowed origin: %+v", r)
	}
}

func requireSuccess(t *testing.T, r reply) {
	t.Helper()
	if r.Status != http.StatusOK {
		t.Fatalf("control not established: a GET without an origin: %+v", r)
	}
}
