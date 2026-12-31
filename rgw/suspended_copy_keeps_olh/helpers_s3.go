package suspended_copy_keeps_olh

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const data = "bytes at the time of the copy"

// reply is the answer to a request, or Lost if the connection ended before the
// whole answer arrived.
type reply struct {
	Status int
	Body   string
	Lost   bool
}

// complete is the answer with the data of the copy.
var complete = reply{Status: http.StatusOK, Body: data}

// put creates the bucket or an object. They go with the cluster: a crashed gateway cannot
// purge them.
func put(lab *harness.Lab, path, body string, headers http.Header) {
	lab.T.Helper()
	requireStatus(lab.T, send(lab, http.MethodPut, path, body, headers), http.StatusOK)
}

func get(lab *harness.Lab, path string) reply {
	lab.T.Helper()
	return send(lab, http.MethodGet, path, "", nil)
}

func deleteObject(lab *harness.Lab, path string) {
	lab.T.Helper()
	requireStatus(lab.T, send(lab, http.MethodDelete, path, "", nil), http.StatusNoContent)
}

// send signs and sends a request once. A connection that ends before the whole
// answer arrived is an observation, not a failure.
func send(lab *harness.Lab, method, path, body string, headers http.Header) reply {
	lab.T.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, method, lab.S3.Endpoint+path, strings.NewReader(body))
	if err != nil {
		lab.T.Fatal(err)
	}
	for name, values := range headers {
		request.Header[name] = values
	}
	harness.S3Sign(request, lab.S3, []byte(body), time.Now().UTC(), "s3")
	response, err := lab.S3.HTTP.Do(request)
	if lab.Ctx.Err() != nil {
		lab.T.Fatal(lab.Ctx.Err())
	}
	if err != nil {
		lab.T.Logf("%s %s: %v", method, path, err)
		return reply{Lost: true}
	}
	answer, err := io.ReadAll(response.Body)
	if closeErr := response.Body.Close(); err == nil && closeErr != nil {
		lab.T.Fatal(closeErr)
	}
	r := reply{Status: response.StatusCode, Body: string(answer), Lost: err != nil}
	lab.T.Logf("%s %s: status %d %s, %d bytes, complete %t", method, path, r.Status, harness.S3ErrorCode(answer), len(r.Body), !r.Lost)
	return r
}

func requireStatus(t *testing.T, r reply, status int) {
	t.Helper()
	if r.Lost || r.Status != status {
		t.Fatalf("condition not established: got %+v, want status %d", r, status)
	}
}

func requireData(t *testing.T, object string, r reply) {
	t.Helper()
	if r != complete {
		t.Fatalf("control not established: %s: %+v, want %+v", object, r, complete)
	}
}
