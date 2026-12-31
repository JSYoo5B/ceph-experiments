package persistent_topic_queue_shared_by_tenants

import (
	"encoding/xml"
	"net/http"
	"net/url"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
)

// createTenant creates a tenant with a user and returns a client with the
// credentials of the user.
func createTenant(lab *harness.Lab, name string) harness.S3Client {
	lab.T.Helper()
	created, err := lab.Gateway.CreateUser(lab.Ctx, rgw.UserConfig{ID: "user", Tenant: name, DisplayName: name})
	if err != nil {
		lab.T.Fatal(err)
	}
	client := lab.S3
	client.AccessKey, client.SecretKey, err = created.CreationKey().Credentials()
	if err != nil {
		lab.T.Fatal(err)
	}
	return client
}

// createTopic creates a persistent topic that sends its events to the endpoint. It returns
// the ARN of the topic.
func createTopic(lab *harness.Lab, tenant harness.S3Client, name, endpoint string) string {
	lab.T.Helper()
	r := sendSNS(lab, tenant, url.Values{
		"Action": {"CreateTopic"}, "Name": {name},
		"Attributes.entry.1.key": {"push-endpoint"}, "Attributes.entry.1.value": {endpoint},
		"Attributes.entry.2.key": {"persistent"}, "Attributes.entry.2.value": {"true"},
	})
	harness.S3Require(lab.T, r, http.StatusOK)
	var created struct {
		ARN string `xml:"CreateTopicResult>TopicArn"`
	}
	if err := xml.Unmarshal(r.Body, &created); err != nil || created.ARN == "" {
		lab.T.Fatalf("the topic %s has no ARN (%v): %s", name, err, r.Body)
	}
	return created.ARN
}

func deleteTopic(lab *harness.Lab, tenant harness.S3Client, arn string) {
	lab.T.Helper()
	harness.S3Require(lab.T, sendSNS(lab, tenant, url.Values{"Action": {"DeleteTopic"}, "TopicArn": {arn}}), http.StatusOK)
}

func sendSNS(lab *harness.Lab, tenant harness.S3Client, form url.Values) harness.S3Response {
	lab.T.Helper()
	return harness.S3Do(lab.T, lab.Ctx, tenant, "sns", http.MethodPost, "/", []byte(form.Encode()), http.Header{"Content-Type": {"application/x-www-form-urlencoded"}})
}

// createNotifyingBucket creates a bucket that sends an event to the topic for each upload.
func createNotifyingBucket(lab *harness.Lab, tenant harness.S3Client, bucket, topicARN string) {
	lab.T.Helper()
	put := func(path, body string) {
		lab.T.Helper()
		harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, tenant, "s3", http.MethodPut, path, []byte(body), nil), http.StatusOK)
	}
	put("/"+bucket, "")
	put("/"+bucket+"?notification", "<NotificationConfiguration><TopicConfiguration><Id>all</Id><Topic>"+topicARN+"</Topic><Event>s3:ObjectCreated:*</Event></TopicConfiguration></NotificationConfiguration>")
}

// answer is the status of an answer and the S3 code of an error.
type answer struct {
	Status int
	Code   string
}

// upload stores an object. Its key names the event.
func upload(lab *harness.Lab, tenant harness.S3Client, bucket, key string) answer {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, tenant, "s3", http.MethodPut, "/"+bucket+"/"+key, []byte("data"), nil)
	return answer{Status: r.Code, Code: harness.S3ErrorCode(r.Body)}
}

func requireStored(t *testing.T, a answer) {
	t.Helper()
	if a.Status != http.StatusOK {
		t.Fatalf("condition not established: an upload has the answer %+v", a)
	}
}
