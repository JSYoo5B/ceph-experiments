package multidelete_notification_use_after_free

import (
	"context"
	_ "embed"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	endpointPort = "8181"
	// eventLog is the log of the endpoint in the container of the gateway.
	eventLog = "/tmp/events.log"
)

// receiveEventsProgram is the endpoint. It runs next to the gateway.
//
//go:embed receive_events.py
var receiveEventsProgram []byte

// startEndpoint starts the endpoint, which answers each event after the delay, and waits
// for its log.
func startEndpoint(lab *harness.Lab, delay time.Duration) {
	lab.T.Helper()
	const program = "/tmp/receive_events.py"
	if err := lab.Gateway.CopyToContainer(lab.Ctx, receiveEventsProgram, program, 0o644); err != nil {
		lab.T.Fatal(err)
	}
	lab.ExecIn(lab.Gateway, "sh", "-c", fmt.Sprintf("nohup python3 %s %s %g %s >/tmp/endpoint.out 2>&1 &", program, endpointPort, delay.Seconds(), eventLog))
	_, err := harness.Poll(lab.Ctx, time.Minute, 10*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.Gateway, "cat", eventLog)
		return string(out), code == 0, err
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the endpoint: %v", err)
	}
}

// createTopic creates a topic that is not persistent and returns its ARN.
func createTopic(lab *harness.Lab, name string) string {
	lab.T.Helper()
	form := url.Values{
		"Action": {"CreateTopic"}, "Name": {name},
		"Attributes.entry.1.key": {"push-endpoint"}, "Attributes.entry.1.value": {"http://127.0.0.1:" + endpointPort + "/" + name},
	}
	r := send(lab, "sns", http.MethodPost, "/", form.Encode(), http.Header{"Content-Type": {"application/x-www-form-urlencoded"}})
	requireStatus(lab.T, r, http.StatusOK)
	var created struct {
		ARN string `xml:"CreateTopicResult>TopicArn"`
	}
	if err := xml.Unmarshal([]byte(r.Body), &created); err != nil || created.ARN == "" {
		lab.T.Fatalf("the topic %s has no ARN (%v): %s", name, err, r.Body)
	}
	return created.ARN
}

// sendRemovalsTo makes the bucket send an event for each removal to the topics.
func sendRemovalsTo(lab *harness.Lab, bucket string, topics ...string) {
	lab.T.Helper()
	var document strings.Builder
	document.WriteString("<NotificationConfiguration>")
	for i, topic := range topics {
		fmt.Fprintf(&document, "<TopicConfiguration><Id>notify-%d</Id><Topic>%s</Topic><Event>s3:ObjectRemoved:*</Event></TopicConfiguration>", i, topic)
	}
	document.WriteString("</NotificationConfiguration>")
	requireStatus(lab.T, send(lab, "s3", http.MethodPut, bucket+"?notification", document.String(), nil), http.StatusOK)
}

// waitEvents waits at most 20 seconds until the endpoint has count events about keys with
// the prefix, and returns how many it has.
func waitEvents(lab *harness.Lab, prefix string, count int) int {
	lab.T.Helper()
	found := 0
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(time.Second) {
		state, err := lab.Gateway.State(lab.Ctx)
		if err != nil {
			lab.T.Fatal(err)
		}
		// The endpoint ends with the container of the gateway.
		if !state.Running {
			break
		}
		code, out, err := harness.ExecCombined(lab.Ctx, lab.Gateway, "cat", eventLog)
		if err != nil || code != 0 {
			continue
		}
		if found = countEvents(string(out), prefix); found >= count {
			break
		}
	}
	lab.T.Logf("%d events about %s", found, prefix)
	return found
}

// countEvents returns the number of events in the log of the endpoint about keys with the
// prefix.
func countEvents(log, prefix string) int {
	n := 0
	for line := range strings.Lines(log) {
		if fields := strings.Fields(line); len(fields) == 2 && strings.HasPrefix(fields[1], prefix) {
			n++
		}
	}
	return n
}

func requireEvents(t *testing.T, got, want int) {
	t.Helper()
	if got != want {
		t.Fatalf("control not established: a single removal sent %d events, want %d", got, want)
	}
}
