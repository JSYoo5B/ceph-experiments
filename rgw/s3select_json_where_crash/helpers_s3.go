package s3select_json_where_crash

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket = "/tc-select"
	object = bucket + "/object"
	// selectRequest runs the SQL query %s on a JSON document.
	selectRequest = `<SelectObjectContentRequest xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Expression>%s</Expression><ExpressionType>SQL</ExpressionType><InputSerialization><JSON><Type>DOCUMENT</Type></JSON></InputSerialization><OutputSerialization><JSON/></OutputSerialization></SelectObjectContentRequest>`
)

// reply is the answer to a request, or Lost if the connection ended before the whole answer
// arrived.
type reply struct {
	Status int
	Body   string
	Lost   bool
}

// answered reports whether the gateway answered a query completely, with an error or not.
func (r reply) answered() bool {
	return !r.Lost && (r.Status == http.StatusOK || r.Status == http.StatusBadRequest)
}

func (r reply) is(body string) bool {
	return !r.Lost && r.Status == http.StatusOK && r.Body == body
}

func requireData(t *testing.T, r reply, data string) {
	t.Helper()
	if r.Lost || r.Status != http.StatusOK || !strings.Contains(r.Body, data) {
		t.Fatalf("control not established: a query that names the array: %+v", r)
	}
}

// store creates the bucket with the object. The bucket goes with the cluster, because a
// crashed gateway cannot purge it.
func store(lab *harness.Lab, document string) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket, nil, nil), http.StatusOK)
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, object, []byte(document), nil), http.StatusOK)
}

func query(lab *harness.Lab, expression string) reply {
	lab.T.Helper()
	lab.T.Log(expression)
	return send(lab, http.MethodPost, object+"?select=&select-type=2", fmt.Sprintf(selectRequest, expression))
}

func get(lab *harness.Lab) reply {
	lab.T.Helper()
	return send(lab, http.MethodGet, object, "")
}

// send signs and sends a request once. A connection that ends before the whole answer
// arrived is an observation, not a failure.
func send(lab *harness.Lab, method, path, body string) reply {
	lab.T.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, method, lab.S3.Endpoint+path, strings.NewReader(body))
	if err != nil {
		lab.T.Fatal(err)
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
	lab.T.Logf("%s %s: %+v", method, path, r)
	return r
}
