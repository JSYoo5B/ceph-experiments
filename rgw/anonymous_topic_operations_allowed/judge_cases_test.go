package anonymous_topic_operations_allowed_test

import "testing"

const arn = "arn:aws:sns:default::tc-anonymous"

func TestTopicARN(t *testing.T) {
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

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		creation              creation
		reproduced, wantError bool
	}{
		"created":                {creation{200, "", arn, true}, true, false},
		"refused as invalid":     {creation{400, "InvalidRequest", "", false}, false, false},
		"refused without access": {creation{403, "AccessDenied", "", false}, false, false},
		"answered, not listed":   {creation{200, "", arn, false}, false, true},
		"refused, but listed":    {creation{403, "AccessDenied", "", true}, false, true},
		"no ARN":                 {creation{200, "", "", true}, false, true},
		"a server error":         {creation{500, "InternalError", "", false}, false, true},
		"no S3 error":            {creation{404, "", "", false}, false, true},
	} {
		symptoms, err := judge(c.creation)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
