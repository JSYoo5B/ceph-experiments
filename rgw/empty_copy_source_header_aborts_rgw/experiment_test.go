package empty_copy_source_header_aborts_rgw

import (
	"net/http"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestEmptyCopySource sends a PUT whose header for the source of a copy is empty.
func TestEmptyCopySource(t *testing.T) {
	// Given a gateway that stores an object from a PUT without the header, and copies it
	// with a header that names it.
	lab := harness.Start(t)
	createBucket(lab)
	requireStored(lab, "/source", []byte(data), nil)
	requireStored(lab, "/copy", nil, http.Header{"X-Amz-Copy-Source": {bucket + "/source"}})

	// When a PUT has the header with an empty value.
	reply := put(lab, "/empty", http.Header{"X-Amz-Copy-Source": {""}})
	gateway := readGateway(lab, reply)
	servesSource := serves(lab, "/source")

	// Then the gateway refuses the request and keeps serving. The defect is reproduced if
	// it aborts when it reads the first character of the empty name.
	switch {
	case reply.Lost && !gateway.Running && !servesSource && strings.Contains(gateway.Assertion, "string_view"):
		lab.Reproduced("the gateway aborted on a character of an empty string view and the PUT got no answer")
	case reply == putReply{Status: http.StatusBadRequest, Code: "InvalidArgument"} && gateway == gatewayState{Running: true} && servesSource:
		lab.NotReproduced()
	default:
		t.Fatalf("the gateway neither refused the PUT nor aborted at the empty name: %+v, %+v, serves the source: %t", reply, gateway, servesSource)
	}
}
