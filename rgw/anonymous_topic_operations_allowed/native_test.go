package anonymous_topic_operations_allowed_test

import (
	"encoding/xml"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// formType is the content type of a request to the SNS API.
const formType = "application/x-www-form-urlencoded"

// TestAnonymousTopic reports whether an unsigned request can create a
// notification topic.
func TestAnonymousTopic(t *testing.T) {
	// Given a gateway where a user can create and list topics.
	lab := harness.Start(t)
	signed := harness.S3Do(t, lab.Ctx, lab.S3, "sns", http.MethodPost, "/", []byte(createTopic("tc-signed")), http.Header{"Content-Type": {formType}})
	if signed.Code != http.StatusOK || !listed(t, lab, "tc-signed") {
		t.Fatalf("control not established: a signed CreateTopic answered %d %s", signed.Code, harness.S3ErrorCode(signed.Body))
	}

	// When an unsigned request creates another topic.
	request, err := http.NewRequestWithContext(lab.Ctx, http.MethodPost, lab.S3.Endpoint+"/", strings.NewReader(createTopic("tc-anonymous")))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", formType)
	r := harness.HTTPDo(t, lab.S3.HTTP, request)

	// Then an affected version answers with its ARN and lists it, and a fixed
	// one refuses the request.
	got := creation{Status: r.Code, Code: harness.S3ErrorCode(r.Body), ARN: topicARN(r.Body), Listed: listed(t, lab, "tc-anonymous")}
	t.Logf("unsigned CreateTopic: %+v", got)
	lab.Report(judge(got))
}

// createTopic returns the form that creates a topic with an HTTP endpoint.
// Nothing listens there, because nothing is published.
func createTopic(name string) string {
	return url.Values{
		"Action":                   {"CreateTopic"},
		"Name":                     {name},
		"Attributes.entry.1.key":   {"push-endpoint"},
		"Attributes.entry.1.value": {"http://127.0.0.1:9"},
	}.Encode()
}

// listed reports whether the signed user sees a topic with name.
func listed(t *testing.T, lab *harness.Lab, name string) bool {
	t.Helper()
	r := harness.S3Do(t, lab.Ctx, lab.S3, "sns", http.MethodPost, "/", []byte("Action=ListTopics"), http.Header{"Content-Type": {formType}})
	harness.S3Require(t, r, http.StatusOK)
	var list struct {
		ARNs []string `xml:"ListTopicsResult>Topics>member>TopicArn"`
	}
	if err := xml.Unmarshal(r.Body, &list); err != nil {
		t.Fatal(err)
	}
	t.Logf("topics: %v", list.ARNs)
	return slices.ContainsFunc(list.ARNs, func(arn string) bool { return strings.HasSuffix(arn, ":"+name) })
}
