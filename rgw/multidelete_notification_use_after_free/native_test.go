package multidelete_notification_use_after_free_test

import (
	"context"
	"crypto/md5"
	_ "embed"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	notified, plain = "/tc-notified", "/tc-plain"
	// received is the log of the endpoint in the container of the gateway.
	received = "/tmp/events.log"
	objects  = 5
	rounds   = 3
)

//go:embed endpoint.py
var endpoint []byte

// TestDeleteObjectsNotified reports whether a DeleteObjects request crashes the
// gateway when the removals are sent to an endpoint for notifications.
func TestDeleteObjectsNotified(t *testing.T) {
	// Given a bucket whose removals go to two topics with a slow endpoint. A
	// single removal sends its two events, and DeleteObjects works in a bucket
	// without notifications.
	lab := harness.Start(t)
	startEndpoint(t, lab)
	// The buckets go with the cluster: a crashed gateway cannot purge them.
	for _, bucket := range []string{notified, plain} {
		require(t, send(t, lab, "s3", http.MethodPut, bucket, "", nil), http.StatusOK)
	}
	notify(t, lab, createTopic(t, lab, "first"), createTopic(t, lab, "second"))
	require(t, send(t, lab, "s3", http.MethodPut, notified+"/single", "data", nil), http.StatusOK)
	require(t, send(t, lab, "s3", http.MethodDelete, notified+"/single", "", nil), http.StatusNoContent)
	if n := waitEvents(t, lab, "single", 2); n != 2 {
		t.Fatalf("control not established: a single removal sent %d events", n)
	}
	upload(t, lab, plain, "plain")
	if r := deleteObjects(t, lab, plain, "plain"); r.Deleted != objects {
		t.Fatalf("control not established: DeleteObjects without notifications: %+v", r)
	}

	// When DeleteObjects removes several objects, three times in a row or until
	// the gateway ends.
	var results []round
	for i := range rounds {
		prefix := fmt.Sprintf("round-%d", i)
		upload(t, lab, notified, prefix)
		r := round{Reply: deleteObjects(t, lab, notified, prefix)}
		r.Events = waitEvents(t, lab, prefix, 2*objects)
		r.Gateway = readGateway(t, lab)
		t.Logf("%s: %d events, gateway running %t, crash report:\n%s", prefix, r.Events, r.Gateway.Running, r.Gateway.Crash)
		results = append(results, r)
		if !r.Gateway.Running {
			break
		}
	}

	// Then an affected gateway ends the request before the events are sent and
	// crashes on its memory, and the others send all events and keep running.
	lab.Report(judge(results))
}

// startEndpoint starts the endpoint next to the gateway and waits for its log.
func startEndpoint(t *testing.T, lab *harness.Lab) {
	t.Helper()
	const program = "/tmp/endpoint.py"
	if err := lab.Gateway.CopyToContainer(lab.Ctx, endpoint, program, 0o644); err != nil {
		t.Fatal(err)
	}
	lab.ExecIn(lab.Gateway, "sh", "-c", "nohup python3 "+program+" "+received+" >/tmp/endpoint.out 2>&1 &")
	_, err := harness.Poll(lab.Ctx, time.Minute, 10*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.Gateway, "cat", received)
		return string(out), code == 0, err
	})
	if err != nil {
		t.Fatalf("condition not established: the endpoint: %v", err)
	}
}

// createTopic creates a topic that is not persistent and returns its ARN.
func createTopic(t *testing.T, lab *harness.Lab, name string) string {
	t.Helper()
	form := url.Values{
		"Action": {"CreateTopic"}, "Name": {name},
		"Attributes.entry.1.key": {"push-endpoint"}, "Attributes.entry.1.value": {"http://127.0.0.1:8181/" + name},
	}
	r := send(t, lab, "sns", http.MethodPost, "/", form.Encode(), http.Header{"Content-Type": {"application/x-www-form-urlencoded"}})
	require(t, r, http.StatusOK)
	var created struct {
		ARN string `xml:"CreateTopicResult>TopicArn"`
	}
	if err := xml.Unmarshal([]byte(r.Body), &created); err != nil || created.ARN == "" {
		t.Fatalf("the topic %s has no ARN (%v): %s", name, err, r.Body)
	}
	return created.ARN
}

// notify sends the removals in the bucket to the topics.
func notify(t *testing.T, lab *harness.Lab, topics ...string) {
	t.Helper()
	var document strings.Builder
	document.WriteString("<NotificationConfiguration>")
	for i, topic := range topics {
		fmt.Fprintf(&document, "<TopicConfiguration><Id>notify-%d</Id><Topic>%s</Topic><Event>s3:ObjectRemoved:*</Event></TopicConfiguration>", i, topic)
	}
	document.WriteString("</NotificationConfiguration>")
	require(t, send(t, lab, "s3", http.MethodPut, notified+"?notification", document.String(), nil), http.StatusOK)
}

func upload(t *testing.T, lab *harness.Lab, bucket, prefix string) {
	t.Helper()
	for i := range objects {
		require(t, send(t, lab, "s3", http.MethodPut, fmt.Sprintf("%s/%s-%d", bucket, prefix, i), "data", nil), http.StatusOK)
	}
}

// deleteObjects removes the objects that upload stored with prefix.
func deleteObjects(t *testing.T, lab *harness.Lab, bucket, prefix string) reply {
	t.Helper()
	var document strings.Builder
	document.WriteString("<Delete>")
	for i := range objects {
		fmt.Fprintf(&document, "<Object><Key>%s-%d</Key></Object>", prefix, i)
	}
	document.WriteString("</Delete>")
	sum := md5.Sum([]byte(document.String()))
	r := send(t, lab, "s3", http.MethodPost, bucket+"?delete", document.String(), http.Header{"Content-Md5": {base64.StdEncoding.EncodeToString(sum[:])}})
	r.Deleted = strings.Count(r.Body, "<Deleted>")
	return r
}

// waitEvents waits at most 20 seconds until the endpoint has count events about
// keys with prefix, and returns how many it has.
func waitEvents(t *testing.T, lab *harness.Lab, prefix string, count int) int {
	t.Helper()
	found := 0
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(time.Second) {
		state, err := lab.Gateway.State(lab.Ctx)
		if err != nil {
			t.Fatal(err)
		}
		// The endpoint ends with the container of the gateway.
		if !state.Running {
			break
		}
		code, out, err := harness.ExecCombined(lab.Ctx, lab.Gateway, "cat", received)
		if err != nil || code != 0 {
			continue
		}
		if found = countEvents(string(out), prefix); found >= count {
			break
		}
	}
	return found
}

func require(t *testing.T, r reply, status int) {
	t.Helper()
	if r.Lost || r.Status != status {
		t.Fatalf("got %+v, want status %d", r, status)
	}
}

// send signs and sends a request once. A connection that ends before the whole
// answer arrived is an observation, not a failure.
func send(t *testing.T, lab *harness.Lab, service, method, path, body string, headers http.Header) reply {
	t.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, method, lab.S3.Endpoint+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for name, values := range headers {
		request.Header[name] = values
	}
	harness.S3Sign(request, lab.S3, []byte(body), time.Now().UTC(), service)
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
	t.Logf("%s %s: status %d, complete %t", method, path, r.Status, !r.Lost)
	return r
}

// readGateway reads the state and the log of the gateway. radosgw is the first
// process of its container, so the container stops with it.
func readGateway(t *testing.T, lab *harness.Lab) gateway {
	t.Helper()
	state, err := lab.Gateway.State(lab.Ctx)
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
	return gateway{Running: state.Running, Crash: crashReport(string(log))}
}
