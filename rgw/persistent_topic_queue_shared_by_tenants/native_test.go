package persistent_topic_queue_shared_by_tenants_test

import (
	"context"
	_ "embed"
	"encoding/xml"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
)

const (
	// received is the log of the endpoint in the client container.
	received = "/tmp/events.log"
	// bound is the time that events get to arrive. The gateway looks for new
	// queues every 30 seconds.
	bound = 2 * time.Minute
)

//go:embed endpoint.py
var endpoint []byte

// TestTopicOfAnotherTenant reports whether the deletion of a persistent topic
// breaks the topic of the same name in another tenant.
func TestTopicOfAnotherTenant(t *testing.T) {
	// Given two tenants with a persistent topic each. If the topics have different
	// names, the deletion of one does not touch the events of the other.
	lab := harness.Start(t)
	if err := lab.Client.CopyToContainer(lab.Ctx, endpoint, "/tmp/endpoint.py", 0o644); err != nil {
		t.Fatal(err)
	}
	one, two := createTenant(t, lab, "tcone"), createTenant(t, lab, "tctwo")
	if o := deleteOther(t, lab, one, two, "tc-one", "tc-two"); o != intact {
		t.Fatalf("control not established: topics with different names: %+v", o)
	}

	// When the topics have the same name.
	o := deleteOther(t, lab, one, two, "tc-shared", "tc-shared")

	// Then an affected gateway has one queue for both and removes it with the first
	// topic, and a fixed one has a queue for each.
	lab.Report(judge(o))
}

// createTenant creates a tenant with a user and returns a client with the
// credentials of the user.
func createTenant(t *testing.T, lab *harness.Lab, name string) harness.S3Client {
	t.Helper()
	created, err := lab.Gateway.CreateUser(lab.Ctx, rgw.UserConfig{ID: "user", Tenant: name, DisplayName: name})
	if err != nil {
		t.Fatal(err)
	}
	client := lab.S3
	client.AccessKey, client.SecretKey, err = created.CreationKey().Credentials()
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// deleteOther deletes the topic of tenant one while an event of tenant two waits
// for the endpoint, and reports what becomes of the events of tenant two.
func deleteOther(t *testing.T, lab *harness.Lab, one, two harness.S3Client, topicOne, topicTwo string) outcome {
	t.Helper()
	address := startEndpoint(t, lab)
	bucketOne, bucketTwo := "/"+topicOne+"-first", "/"+topicTwo+"-second"
	arn := attach(t, lab, one, bucketOne, topicOne, address)
	attach(t, lab, two, bucketTwo, topicTwo, address)
	for bucket, client := range map[string]harness.S3Client{bucketOne: one, bucketTwo: two} {
		harness.S3Require(t, put(t, lab, client, bucket+"/before", "data"), http.StatusOK)
	}
	before := []string{topicOne + "-first-before", topicTwo + "-second-before"}
	if got := wait(t, lab, before); slices.Contains(got, false) {
		t.Fatalf("condition not established: the first events of both tenants: %v", got)
	}

	lab.Exec("sh", "-c", "kill $(cat /tmp/endpoint.pid)")
	harness.S3Require(t, put(t, lab, two, bucketTwo+"/queued", "data"), http.StatusOK)
	// The gateway tries to deliver the event and keeps it.
	time.Sleep(5 * time.Second)
	if slices.Contains(strings.Fields(lab.Exec("cat", received)), topicTwo+"-second-queued") {
		t.Fatal("condition not established: the event does not wait")
	}
	harness.S3Require(t, sns(t, lab, one, url.Values{"Action": {"DeleteTopic"}, "TopicArn": {arn}}), http.StatusOK)
	startEndpoint(t, lab)
	later := put(t, lab, two, bucketTwo+"/later", "data")
	got := wait(t, lab, []string{topicTwo + "-second-queued", topicTwo + "-second-later"})
	o := outcome{Queued: got[0], LaterStatus: later.Code, LaterCode: harness.S3ErrorCode(later.Body), Later: got[1]}
	t.Logf("topics %s and %s: %+v", topicOne, topicTwo, o)
	return o
}

// startEndpoint starts the endpoint in the client container and returns its URL.
func startEndpoint(t *testing.T, lab *harness.Lab) string {
	t.Helper()
	// An endpoint that already runs keeps the port, and this one ends.
	lab.Exec("sh", "-c", "curl -s -o /dev/null http://127.0.0.1:8181 || { nohup python3 /tmp/endpoint.py "+received+" >/tmp/endpoint.out 2>&1 & echo $! > /tmp/endpoint.pid; }")
	_, err := harness.Poll(lab.Ctx, time.Minute, 10*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.Client, "curl", "-s", "-o", "/dev/null", "http://127.0.0.1:8181")
		return string(out), code == 0, err
	})
	if err != nil {
		t.Fatalf("condition not established: the endpoint: %v", err)
	}
	return "http://" + strings.Fields(lab.Exec("hostname", "-i"))[0] + ":8181"
}

// attach creates a persistent topic and a bucket that sends its events there. It
// returns the ARN of the topic.
func attach(t *testing.T, lab *harness.Lab, client harness.S3Client, bucket, topic, address string) string {
	t.Helper()
	r := sns(t, lab, client, url.Values{
		"Action": {"CreateTopic"}, "Name": {topic},
		"Attributes.entry.1.key": {"push-endpoint"}, "Attributes.entry.1.value": {address},
		"Attributes.entry.2.key": {"persistent"}, "Attributes.entry.2.value": {"true"},
	})
	harness.S3Require(t, r, http.StatusOK)
	var created struct {
		ARN string `xml:"CreateTopicResult>TopicArn"`
	}
	if err := xml.Unmarshal(r.Body, &created); err != nil || created.ARN == "" {
		t.Fatalf("the topic %s has no ARN (%v): %s", topic, err, r.Body)
	}
	harness.S3Require(t, put(t, lab, client, bucket, ""), http.StatusOK)
	harness.S3Require(t, put(t, lab, client, bucket+"?notification", "<NotificationConfiguration><TopicConfiguration><Id>all</Id><Topic>"+created.ARN+"</Topic><Event>s3:ObjectCreated:*</Event></TopicConfiguration></NotificationConfiguration>"), http.StatusOK)
	return created.ARN
}

func sns(t *testing.T, lab *harness.Lab, client harness.S3Client, form url.Values) harness.S3Response {
	t.Helper()
	return harness.S3Do(t, lab.Ctx, client, "sns", http.MethodPost, "/", []byte(form.Encode()), http.Header{"Content-Type": {"application/x-www-form-urlencoded"}})
}

// put sends a PUT request. An object gets the name of its bucket as a prefix, so
// that the key names the event.
func put(t *testing.T, lab *harness.Lab, client harness.S3Client, path, body string) harness.S3Response {
	t.Helper()
	if bucket, name, isObject := strings.Cut(path[1:], "/"); isObject {
		path = "/" + bucket + "/" + bucket + "-" + name
	}
	return harness.S3Do(t, lab.Ctx, client, "s3", http.MethodPut, path, []byte(body), nil)
}

// wait waits for the events of the objects and reports which arrived.
func wait(t *testing.T, lab *harness.Lab, keys []string) []bool {
	t.Helper()
	arrived := make([]bool, len(keys))
	for start := time.Now(); time.Since(start) < bound && slices.Contains(arrived, false); time.Sleep(time.Second) {
		log := strings.Fields(lab.Exec("cat", received))
		for i, key := range keys {
			arrived[i] = slices.Contains(log, key)
		}
	}
	t.Logf("events of %q arrived: %v", keys, arrived)
	return arrived
}
