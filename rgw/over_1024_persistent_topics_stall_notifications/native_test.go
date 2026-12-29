package over_1024_persistent_topics_stall_notifications_test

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

const (
	persistent, direct = "/tc-persistent", "/tc-direct"
	// received is the log of the endpoint in the client container.
	received = "/tmp/events.log"
	// topics is one more than the gateway reads at once.
	topics = 1025
	// bound is the time that an event gets to arrive. After a restart the gateway
	// waits up to 90 seconds for the locks of the old process.
	bound = 4 * time.Minute
)

//go:embed endpoint.py
var endpoint []byte

// TestManyPersistentTopics reports whether events of persistent topics are not
// delivered any more if there are more than 1024 topics.
func TestManyPersistentTopics(t *testing.T) {
	// Given a bucket with a persistent topic and one with a topic that is not. The
	// events of both arrive, also after a restart of the gateway.
	lab := harness.Start(t)
	address := startEndpoint(t, lab)
	first := createTopic(t, lab, "tc-persistent-0", address, true)
	for bucket, topic := range map[string]string{persistent: first, direct: createTopic(t, lab, "tc-direct", address, false)} {
		put(t, lab, bucket, "")
		put(t, lab, bucket+"?notification", "<NotificationConfiguration><TopicConfiguration><Id>all</Id><Topic>"+topic+"</Topic><Event>s3:ObjectCreated:*</Event></TopicConfiguration></NotificationConfiguration>")
	}
	restart(t, lab)
	if got := upload(t, lab, "few"); got != (delivery{Persistent: true, Direct: true}) {
		t.Fatalf("control not established: the events with one persistent topic: %+v", got)
	}

	// When there are 1025 persistent topics and the gateway starts again.
	for i := 1; i < topics; i++ {
		createTopic(t, lab, fmt.Sprintf("tc-persistent-%d", i), address, true)
	}
	restart(t, lab)
	got := upload(t, lab, "many")

	// Then an affected gateway reads the same 1024 topics again and again and
	// delivers no event of a persistent one, and a fixed one delivers both.
	lab.Report(judge(got))
}

// startEndpoint starts the endpoint in the client container, which outlives the
// gateway, and returns its URL.
func startEndpoint(t *testing.T, lab *harness.Lab) string {
	t.Helper()
	const program = "/tmp/endpoint.py"
	if err := lab.Client.CopyToContainer(lab.Ctx, endpoint, program, 0o644); err != nil {
		t.Fatal(err)
	}
	lab.Exec("sh", "-c", "nohup python3 "+program+" "+received+" >/tmp/endpoint.out 2>&1 &")
	_, err := harness.Poll(lab.Ctx, time.Minute, 10*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.Client, "cat", received)
		return string(out), code == 0, err
	})
	if err != nil {
		t.Fatalf("condition not established: the endpoint: %v", err)
	}
	return "http://" + strings.Fields(lab.Exec("hostname", "-i"))[0] + ":8181"
}

// createTopic creates a topic and returns its ARN.
func createTopic(t *testing.T, lab *harness.Lab, name, address string, persistent bool) string {
	t.Helper()
	form := url.Values{
		"Action": {"CreateTopic"}, "Name": {name},
		"Attributes.entry.1.key": {"push-endpoint"}, "Attributes.entry.1.value": {address},
		"Attributes.entry.2.key": {"persistent"}, "Attributes.entry.2.value": {fmt.Sprint(persistent)},
	}
	r := harness.S3Do(t, lab.Ctx, lab.S3, "sns", http.MethodPost, "/", []byte(form.Encode()), http.Header{"Content-Type": {"application/x-www-form-urlencoded"}})
	harness.S3Require(t, r, http.StatusOK)
	var created struct {
		ARN string `xml:"CreateTopicResult>TopicArn"`
	}
	if err := xml.Unmarshal(r.Body, &created); err != nil || created.ARN == "" {
		t.Fatalf("the topic %s has no ARN (%v): %s", name, err, r.Body)
	}
	return created.ARN
}

func put(t *testing.T, lab *harness.Lab, path, body string) {
	t.Helper()
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, path, []byte(body), nil), http.StatusOK)
}

// restart restarts the gateway.
func restart(t *testing.T, lab *harness.Lab) {
	t.Helper()
	timeout := 30 * time.Second
	if err := lab.Gateway.Stop(lab.Ctx, &timeout); err != nil {
		t.Fatal(err)
	}
	if err := lab.Gateway.Start(lab.Ctx); err != nil {
		t.Fatal(err)
	}
	lab.S3 = lab.S3Client(lab.Gateway)
}

// upload stores an object in each bucket and waits for both events.
func upload(t *testing.T, lab *harness.Lab, name string) delivery {
	t.Helper()
	put(t, lab, persistent+"/persistent-"+name, "data")
	put(t, lab, direct+"/direct-"+name, "data")
	var d delivery
	start := time.Now()
	for time.Since(start) < bound && d != (delivery{Persistent: true, Direct: true}) {
		time.Sleep(time.Second)
		keys := strings.Fields(lab.Exec("cat", received))
		d = delivery{Persistent: slices.Contains(keys, "persistent-"+name), Direct: slices.Contains(keys, "direct-"+name)}
	}
	t.Logf("%s topics: %+v after %s", name, d, time.Since(start).Round(time.Second))
	return d
}
