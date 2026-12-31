package anonymous_topic_operations_allowed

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

// newCreateTopic returns an unsigned request that creates a topic, and its body.
func newCreateTopic(lab *harness.Lab, topic, endpoint string) (*http.Request, []byte) {
	lab.T.Helper()
	form := url.Values{
		"Action":                   {"CreateTopic"},
		"Name":                     {topic},
		"Attributes.entry.1.key":   {"push-endpoint"},
		"Attributes.entry.1.value": {endpoint},
	}.Encode()
	request, err := http.NewRequestWithContext(lab.Ctx, http.MethodPost, lab.S3.Endpoint+"/", strings.NewReader(form))
	if err != nil {
		lab.T.Fatal(err)
	}
	request.Header.Set("Content-Type", formType)
	return request, []byte(form)
}

// answer is the answer to CreateTopic. Code is empty if it has no S3 error, and ARN if it
// has no topic.
type answer struct {
	Status    int
	Code, ARN string
}

func (a answer) hasTopic() bool { return strings.HasPrefix(a.ARN, "arn:aws:sns:") }

func (a answer) isClientError() bool {
	return a.Status >= 400 && a.Status <= 499 && a.Code != "" && a.ARN == ""
}

func send(lab *harness.Lab, request *http.Request) answer {
	lab.T.Helper()
	r := harness.HTTPDo(lab.T, lab.S3.HTTP, request)
	a := answer{Status: r.Code, Code: harness.S3ErrorCode(r.Body), ARN: topicARN(r.Body)}
	lab.T.Logf("CreateTopic: %+v", a)
	return a
}

// topicARN returns the ARN in the answer to CreateTopic, if it has one.
func topicARN(document []byte) string {
	var created struct {
		ARN string `xml:"CreateTopicResult>TopicArn"`
	}
	if xml.Unmarshal(document, &created) != nil {
		return ""
	}
	return created.ARN
}

// userSeesTopic reports whether ListTopics gives the user of the gateway a topic with the
// name.
func userSeesTopic(lab *harness.Lab, topic string) bool {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "sns", http.MethodPost, "/", []byte("Action=ListTopics"), http.Header{"Content-Type": {formType}})
	harness.S3Require(lab.T, r, http.StatusOK)
	var list struct {
		ARNs []string `xml:"ListTopicsResult>Topics>member>TopicArn"`
	}
	if err := xml.Unmarshal(r.Body, &list); err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("topics: %v", list.ARNs)
	return slices.ContainsFunc(list.ARNs, func(arn string) bool { return strings.HasSuffix(arn, ":"+topic) })
}

func requireCreated(t *testing.T, a answer, listed bool) {
	t.Helper()
	if a.Status != http.StatusOK || !listed {
		t.Fatalf("control not established: a signed CreateTopic: %+v, listed %t", a, listed)
	}
}
