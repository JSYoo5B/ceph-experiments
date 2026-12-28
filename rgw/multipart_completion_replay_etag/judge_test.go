package multipart_completion_replay_etag_test

import (
	"encoding/xml"
	"fmt"
	"slices"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// completion is where the answer to a CompleteMultipartUpload has the ETag.
type completion struct {
	XML     string
	Headers []string
}

// judgeReplay returns a symptom for each place where the repeated completion
// lost the ETag. The first one must have it in its XML. Without exactly one
// correct ETag header in the first answer, only the XML decides.
func judgeReplay(expected string, first, replay completion) ([]string, error) {
	if first.XML != expected {
		return nil, fmt.Errorf("first XML ETag %q, want %q", first.XML, expected)
	}
	var symptoms []string
	switch replay.XML {
	case expected:
	case "", `""`:
		symptoms = append(symptoms, "empty replay XML ETag")
	default:
		return nil, fmt.Errorf("unexpected replay XML ETag %q", replay.XML)
	}
	if slices.Equal(first.Headers, []string{expected}) {
		switch {
		case slices.Equal(replay.Headers, first.Headers):
		case len(replay.Headers) == 0 || slices.Equal(replay.Headers, []string{""}) || slices.Equal(replay.Headers, []string{`""`}):
			symptoms = append(symptoms, "missing or empty replay HTTP ETag")
		default:
			return nil, fmt.Errorf("unexpected replay HTTP ETag %q, want %q", replay.Headers, expected)
		}
	}
	return symptoms, nil
}

// An empty element is observable. A missing or ambiguous one is not.
func completionETag(body []byte) (string, error) {
	doc, err := harness.S3ClassifyResultBody(body, "CompleteMultipartUploadResult")
	if err != nil {
		return "", err
	}
	if doc.Error {
		return "", fmt.Errorf("embedded completion error: %s", doc.Code)
	}
	var result struct {
		Tags []string `xml:"ETag"`
	}
	if err := xml.Unmarshal(body, &result); err != nil {
		return "", err
	}
	if len(result.Tags) != 1 {
		return "", fmt.Errorf("expected one completion ETag, got %d", len(result.Tags))
	}
	return result.Tags[0], nil
}
