package multipart_completion_replay_etag

import "testing"

func TestCompletionETag(t *testing.T) {
	const empty = "<CompleteMultipartUploadResult><ETag/></CompleteMultipartUploadResult>"
	for body, want := range map[string]string{
		empty:        "",
		empty + "\n": "",
		`<CompleteMultipartUploadResult xmlns="urn:s3"><ETag>"x-1"</ETag></CompleteMultipartUploadResult>`: `"x-1"`,
	} {
		if got, err := completionETag([]byte(body)); err != nil || got != want {
			t.Errorf("%s: got %q, %v, want %q", body, got, err, want)
		}
	}
	for _, body := range []string{
		"",
		"<Error/>",
		"<CompleteMultipartUploadResult>",
		"<CompleteMultipartUploadResult/>",
		"<CompleteMultipartUploadResult><ETag/><ETag/></CompleteMultipartUploadResult>",
		empty + "<Error/>",
		empty + "text",
	} {
		if _, err := completionETag([]byte(body)); err == nil {
			t.Errorf("accepted %q", body)
		}
	}
}
