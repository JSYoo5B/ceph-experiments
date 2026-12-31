package append_other_storage_class_unreadable

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "tc-append"

// reply is the answer to a request, or Lost if the connection ended before the
// whole answer arrived.
type reply struct {
	Status int
	Body   string
	Lost   bool
}

// String leaves out the bytes of the object.
func (r reply) String() string {
	return fmt.Sprintf("status %d, %d bytes, complete %t", r.Status, len(r.Body), !r.Lost)
}

// appendAt appends data to an object that has position bytes. An empty class names none.
func appendAt(lab *harness.Lab, object string, position int, data, class string) reply {
	lab.T.Helper()
	headers := http.Header{}
	if class != "" {
		headers.Set("X-Amz-Storage-Class", class)
	}
	return send(lab, http.MethodPut, fmt.Sprintf("/%s/%s?append=&position=%d", bucket, object, position), data, headers)
}

func read(lab *harness.Lab, object string) reply {
	lab.T.Helper()
	return send(lab, http.MethodGet, "/"+bucket+"/"+object, "", nil)
}

func requireAppended(t *testing.T, r reply) {
	t.Helper()
	if r.Lost || r.Status != http.StatusOK {
		t.Fatalf("condition not established: an append: %v", r)
	}
}

func requireReply(t *testing.T, got, want reply) {
	t.Helper()
	if got != want {
		t.Fatalf("control not established: the object without a storage class: %v, want %v", got, want)
	}
}

// logPools logs the RADOS objects of the pools, which shows where the parts are.
func logPools(lab *harness.Lab, pools ...string) {
	lab.T.Helper()
	for _, pool := range pools {
		lab.T.Logf("objects in %s:\n%s", pool, lab.Exec("rados", "--pool", pool, "ls"))
	}
}

// send signs and sends a request once. A connection that ends before the whole
// answer arrived is an observation, not a failure.
func send(lab *harness.Lab, method, path, body string, headers http.Header) reply {
	t := lab.T
	t.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, method, lab.S3.Endpoint+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for name, values := range headers {
		request.Header[name] = values
	}
	harness.S3Sign(request, lab.S3, []byte(body), time.Now().UTC(), "s3")
	response, err := lab.S3.HTTP.Do(request)
	if lab.Ctx.Err() != nil {
		t.Fatal(lab.Ctx.Err())
	}
	if err != nil {
		t.Logf("%s %s: %v", method, path, err)
		return reply{Lost: true}
	}
	answer, err := io.ReadAll(response.Body)
	if closeErr := response.Body.Close(); err == nil && closeErr != nil {
		t.Fatal(closeErr)
	}
	r := reply{Status: response.StatusCode, Body: string(answer), Lost: err != nil}
	t.Logf("%s %s: status %d %s, %d bytes, complete %t", method, path, r.Status, harness.S3ErrorCode(answer), len(r.Body), !r.Lost)
	return r
}
