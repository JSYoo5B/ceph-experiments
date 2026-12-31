package anonymous_topic_operations_allowed

import "testing"

func TestTopicARN(t *testing.T) {
	const arn = "arn:aws:sns:default::tc-anonymous"
	for document, want := range map[string]string{
		"<CreateTopicResponse><CreateTopicResult><TopicArn>" + arn + "</TopicArn></CreateTopicResult></CreateTopicResponse>": arn,
		"<Error><Code>InvalidRequest</Code></Error>": "",
		"": "",
	} {
		if got := topicARN([]byte(document)); got != want {
			t.Errorf("%s: got %q, want %q", document, got, want)
		}
	}
}
