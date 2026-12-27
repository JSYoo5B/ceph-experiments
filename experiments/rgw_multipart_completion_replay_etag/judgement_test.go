package rgw_multipart_completion_replay_etag_test

import (
	"encoding/xml"
	"fmt"
	"slices"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// An absent or invalid first header cannot qualify the HTTP comparison.
// The first XML ETag and stored bytes have already been verified by the caller.
func replayETagVerdict(expected, replayXML string, firstHeaders, replayHeaders []string) ([]string, error) {
	var symptoms []string
	switch replayXML {
	case expected:
	case "", `""`:
		symptoms = append(symptoms, "empty replay XML ETag")
	default:
		return nil, fmt.Errorf("unexpected replay XML ETag %q", replayXML)
	}
	if slices.Equal(firstHeaders, []string{expected}) {
		switch {
		case slices.Equal(replayHeaders, firstHeaders):
		case len(replayHeaders) == 0 || slices.Equal(replayHeaders, []string{""}) || slices.Equal(replayHeaders, []string{`""`}):
			symptoms = append(symptoms, "missing or empty replay HTTP ETag")
		default:
			return nil, fmt.Errorf("unexpected replay HTTP ETag %q, want %q", replayHeaders, expected)
		}
	}
	return symptoms, nil
}

// An empty element is observable. A missing or ambiguous one is not.
func completionETag(body []byte) (string, error) {
	doc, err := harness.RGWClassifyResultBody(body, "CompleteMultipartUploadResult")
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
