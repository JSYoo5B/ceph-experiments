package over_1024_persistent_topics_stall_notifications

import (
	"context"
	_ "embed"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// logEventsProgram is the endpoint. It writes the keys of the objects to eventLog.
//
//go:embed log_bucket_events.py
var logEventsProgram []byte

// eventLog is in the client container.
const eventLog = "/tmp/events.log"

// startEndpoint starts the endpoint in the client container, which outlives the gateway, and
// returns its URL.
func startEndpoint(lab *harness.Lab) string {
	lab.T.Helper()
	const program = "/tmp/log_bucket_events.py"
	if err := lab.Client.CopyToContainer(lab.Ctx, logEventsProgram, program, 0o644); err != nil {
		lab.T.Fatal(err)
	}
	lab.Exec("sh", "-c", "nohup python3 "+program+" "+eventLog+" >/tmp/endpoint.out 2>&1 &")
	_, err := harness.Poll(lab.Ctx, time.Minute, 10*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.Client, "cat", eventLog)
		return string(out), code == 0, err
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the endpoint: %v", err)
	}
	return "http://" + strings.Fields(lab.Exec("hostname", "-i"))[0] + ":8181"
}

// createTopic creates a topic and returns its ARN.
func createTopic(lab *harness.Lab, name, endpoint string, persistent bool) string {
	lab.T.Helper()
	form := url.Values{
		"Action": {"CreateTopic"}, "Name": {name},
		"Attributes.entry.1.key": {"push-endpoint"}, "Attributes.entry.1.value": {endpoint},
		"Attributes.entry.2.key": {"persistent"}, "Attributes.entry.2.value": {fmt.Sprint(persistent)},
	}
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "sns", http.MethodPost, "/", []byte(form.Encode()), http.Header{"Content-Type": {"application/x-www-form-urlencoded"}})
	harness.S3Require(lab.T, r, http.StatusOK)
	var created struct {
		ARN string `xml:"CreateTopicResult>TopicArn"`
	}
	if err := xml.Unmarshal(r.Body, &created); err != nil || created.ARN == "" {
		lab.T.Fatalf("the topic %s has no ARN (%v): %s", name, err, r.Body)
	}
	return created.ARN
}

// createBucket creates a bucket that sends an event to the topic for each new object.
func createBucket(lab *harness.Lab, bucket, topicARN string) {
	lab.T.Helper()
	put(lab, "/"+bucket, "")
	put(lab, "/"+bucket+"?notification", "<NotificationConfiguration><TopicConfiguration><Id>all</Id><Topic>"+topicARN+"</Topic><Event>s3:ObjectCreated:*</Event></TopicConfiguration></NotificationConfiguration>")
}

func upload(lab *harness.Lab, bucket, name string) {
	lab.T.Helper()
	put(lab, "/"+bucket+"/"+name, "data")
}

func put(lab *harness.Lab, path, body string) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, path, []byte(body), nil), http.StatusOK)
}

func restartGateway(lab *harness.Lab) {
	lab.T.Helper()
	timeout := 30 * time.Second
	if err := lab.Gateway.Stop(lab.Ctx, &timeout); err != nil {
		lab.T.Fatal(err)
	}
	if err := lab.Gateway.Start(lab.Ctx); err != nil {
		lab.T.Fatal(err)
	}
	lab.S3 = lab.S3Client(lab.Gateway)
}

// waitForEvents waits until the endpoint has logged the events of all objects, or for bound. It
// returns the objects whose events have arrived.
func waitForEvents(lab *harness.Lab, bound time.Duration, objects ...string) []string {
	lab.T.Helper()
	start := time.Now()
	for {
		time.Sleep(time.Second)
		logged := strings.Fields(lab.Exec("cat", eventLog))
		var arrived []string
		for _, object := range objects {
			if slices.Contains(logged, object) {
				arrived = append(arrived, object)
			}
		}
		if len(arrived) == len(objects) || time.Since(start) >= bound {
			lab.T.Logf("the events of %q have arrived after %s", arrived, time.Since(start).Round(time.Second))
			return arrived
		}
	}
}

func requireEvent(t *testing.T, events []string, object string) {
	t.Helper()
	if !slices.Contains(events, object) {
		t.Fatalf("control not established: the event of %s has not arrived, only those of %q", object, events)
	}
}
