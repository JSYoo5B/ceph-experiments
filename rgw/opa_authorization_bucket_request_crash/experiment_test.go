package opa_authorization_bucket_request_crash

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestRequestsWithoutObject sends requests that name no object to a gateway that asks an OPA
// server for authorization.
func TestRequestsWithoutObject(t *testing.T) {
	// Given a gateway that lists the buckets without OPA. It then asks an OPA server, which
	// allows everything, about each request, such as a GET of an object.
	lab := harness.Start(t)
	put(lab, "/tc-opa", "")
	put(lab, "/tc-opa/object", "bytes")
	requireStatus(t, send(lab, http.MethodGet, "/"), http.StatusOK)
	startOPA(lab)
	lab.Exec("ceph", "config", "set", "client.admin", "rgw_use_opa_authz", "true")
	waitUntilAsked(lab, http.MethodGet, "/tc-opa/object")

	// When the user lists the buckets and, if the gateway survives this, creates another one.
	list := send(lab, http.MethodGet, "/")
	create := reply{Lost: true}
	if !list.Lost {
		create = send(lab, http.MethodPut, "/tc-opa-new")
	}
	got := readGateway(lab, create)

	// Then both succeed, and the gateway has asked the OPA server about both. The defect is
	// reproduced if one of them ends the gateway with a segmentation fault.
	switch {
	case list.Lost && got.segfaulted():
		lab.Reproduced("the gateway crashed with a segmentation fault on the list of buckets")
	case create.Lost && got.segfaulted():
		lab.Reproduced("the gateway crashed with a segmentation fault on the creation of a bucket")
	case list.Status == http.StatusOK && create.Status == http.StatusOK && got.healthy() &&
		wasAsked(lab, http.MethodGet, "/") && wasAsked(lab, http.MethodPut, "/tc-opa-new"):
		lab.NotReproduced()
	default:
		t.Fatalf("the requests neither crashed the gateway nor succeeded with OPA: list %+v, create %+v, %+v", list, create, got)
	}
}
