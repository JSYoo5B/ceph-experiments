package s3select_json_where_crash_test

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	object = "/tc-select/object"
	data   = `{"employee": {"name": "raju", "salary": 56000}}`
)

const document = `<SelectObjectContentRequest xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Expression>%s</Expression><ExpressionType>SQL</ExpressionType><InputSerialization><JSON><Type>DOCUMENT</Type></JSON></InputSerialization><OutputSerialization><JSON/></OutputSerialization></SelectObjectContentRequest>`

// TestSelectJSON reports whether a query on a JSON object whose FROM clause does
// not name the array crashes the gateway.
func TestSelectJSON(t *testing.T) {
	// Given an object with a JSON document. A query that names the array returns
	// its data.
	lab := harness.Start(t)
	// The bucket goes with the cluster: a crashed gateway cannot purge it.
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, "/tc-select", nil, nil), http.StatusOK)
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, object, []byte(data), nil), http.StatusOK)
	if r := query(t, lab, "select * from S3Object[*];"); !r.hasData() {
		t.Fatalf("control not established: a query that names the array: %+v", r)
	}

	// When a query has the name of the object alone.
	r := query(t, lab, "select * from S3Object where employee.name=raju;")

	// Then an affected gateway crashes when it reads the path of the FROM clause,
	// and a fixed one answers and still returns the object.
	lab.Report(judge(r, readGateway(t, lab, r), send(t, lab, http.MethodGet, object, "")))
}

func query(t *testing.T, lab *harness.Lab, expression string) reply {
	t.Helper()
	t.Log(expression)
	return send(t, lab, http.MethodPost, object+"?select=&select-type=2", fmt.Sprintf(document, expression))
}

// send signs and sends a request once. A connection that ends before the whole
// answer arrived is an observation, not a failure.
func send(t *testing.T, lab *harness.Lab, method, path, body string) reply {
	t.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, method, lab.S3.Endpoint+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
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
	t.Logf("%s %s: %+v", method, path, r)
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
