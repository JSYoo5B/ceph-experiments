package anonymous_topic_operations_allowed_test

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"
)

// creation is the answer to CreateTopic and whether the topic exists.
type creation struct {
	Status int
	Code   string
	ARN    string
	Listed bool
}

// topicARN returns the ARN in the answer to CreateTopic, if it has one.
func topicARN(document []byte) string {
	var answer struct {
		ARN string `xml:"CreateTopicResult>TopicArn"`
	}
	if xml.Unmarshal(document, &answer) != nil {
		return ""
	}
	return answer.ARN
}

// judge returns the symptom that the unsigned request created the topic.
// Without it the request must have been refused and there must be no topic.
func judge(c creation) ([]string, error) {
	switch {
	case c.Status == http.StatusOK && strings.HasPrefix(c.ARN, "arn:aws:sns:") && c.Listed:
		return []string{"an unsigned request created a topic"}, nil
	case c.Status < 400 || c.Status > 499 || c.Code == "" || c.ARN != "" || c.Listed:
		return nil, fmt.Errorf("the request neither created a topic nor was refused: %+v", c)
	}
	return nil, nil
}
