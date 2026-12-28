package multipart_completion_replay_etag_test

import (
	"slices"
	"testing"
)

func TestJudgeReplay(t *testing.T) {
	const tag = `"etag-1"`
	const xmlLoss = "empty replay XML ETag"
	const headerLoss = "missing or empty replay HTTP ETag"
	valid := []string{tag}
	for _, tc := range []struct {
		name, xml     string
		first, replay []string
		reject        bool
		symptoms      []string
	}{
		{"preserved", tag, valid, valid, false, nil},
		{"no header prerequisite", tag, nil, nil, false, nil},
		{"invalid first header", tag, []string{"other"}, nil, false, nil},
		{"XML lost without header prerequisite", `""`, nil, nil, false, []string{xmlLoss}},
		{"XML lost with header preserved", "", valid, valid, false, []string{xmlLoss}},
		{"HTTP header absent with XML preserved", tag, valid, nil, false, []string{headerLoss}},
		{"HTTP header empty with XML preserved", tag, valid, []string{""}, false, []string{headerLoss}},
		{"both lost", `""`, valid, []string{`""`}, false, []string{xmlLoss, headerLoss}},
		{"unexpected XML", "other", valid, valid, true, nil},
		{"unexpected HTTP header", tag, valid, []string{"other"}, true, nil},
		{"duplicate replay HTTP header", tag, valid, []string{tag, tag}, true, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			symptoms, err := judgeReplay(tag, completion{tag, tc.first}, completion{tc.xml, tc.replay})
			if (err != nil) != tc.reject || !slices.Equal(symptoms, tc.symptoms) {
				t.Fatalf("symptoms=%q err=%v", symptoms, err)
			}
		})
	}
}

func TestJudgeReplayNeedsTheFirstETag(t *testing.T) {
	const tag = `"etag-1"`
	for _, first := range []string{"", `""`, "other"} {
		if got, err := judgeReplay(tag, completion{first, []string{tag}}, completion{"", nil}); err == nil {
			t.Errorf("first XML ETag %q: got %q, want an error", first, got)
		}
	}
}

func TestCompletionETag(t *testing.T) {
	const empty = "<CompleteMultipartUploadResult><ETag/></CompleteMultipartUploadResult>"
	if got, err := completionETag([]byte(empty)); err != nil || got != "" {
		t.Fatalf("empty ETag: %q, %v", got, err)
	}
	for _, body := range []string{"<Error/>", "<CompleteMultipartUploadResult/>", "<CompleteMultipartUploadResult><ETag/><ETag/></CompleteMultipartUploadResult>", empty + "<Error/>", "<CompleteMultipartUploadResult>"} {
		if _, err := completionETag([]byte(body)); err == nil {
			t.Errorf("accepted %q", body)
		}
	}
}
