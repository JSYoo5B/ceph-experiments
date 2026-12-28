package multipart_completion_replay_etag_test

import (
	"bytes"
	"crypto/md5"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket = "tc-replay-etag"
	object = "/" + bucket + "/object"
)

// TestMultipartCompletionReplayETag reports whether a repeated
// CompleteMultipartUpload loses the ETag of the object that the first one
// created.
func TestMultipartCompletionReplayETag(t *testing.T) {
	// Given a multipart upload with one part, whose ETag follows from its bytes.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	payload := []byte("multipart replay body")
	upload := uploadPart(t, lab, payload)

	// When the same signed completion is sent twice.
	first := upload.complete(t, lab)
	replay := upload.complete(t, lab)
	requireStored(t, lab, payload, upload.wantETag)

	// Then an affected version answers the second one without the ETag, and a
	// fixed one with the same ETag.
	lab.Report(judgeReplay(upload.wantETag, first, replay))
}

// partUpload is an upload that only needs its completion.
type partUpload struct {
	// request is the signed completion.
	request *http.Request
	// wantETag is the ETag that the completed object must have.
	wantETag string
}

// uploadPart uploads payload as the only part of a new upload and signs the
// completion.
func uploadPart(t *testing.T, lab *harness.Lab, payload []byte) partUpload {
	t.Helper()
	u := harness.S3StartUpload(t, lab.Ctx, lab.S3, object, nil)
	part := u.Part(t, payload, nil)
	sum := md5.Sum(payload)
	if partTag := part.Headers.Get("ETag"); partTag != fmt.Sprintf("\"%x\"", sum) {
		t.Fatalf("unexpected part ETag %q", partTag)
	}
	body := u.Completion()
	request, err := http.NewRequestWithContext(lab.Ctx, http.MethodPost, lab.S3.Endpoint+u.URL, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	harness.S3Sign(request, lab.S3, body, time.Now().UTC(), "s3")
	return partUpload{request: request, wantETag: fmt.Sprintf("\"%x-1\"", md5.Sum(sum[:]))}
}

// complete sends a copy of the signed completion and requires a result with
// one ETag element.
func (u partUpload) complete(t *testing.T, lab *harness.Lab) completion {
	t.Helper()
	request := u.request.Clone(lab.Ctx)
	body, err := u.request.GetBody()
	if err != nil {
		t.Fatal(err)
	}
	request.Body = body
	r := harness.HTTPDo(t, lab.S3.HTTP, request)
	harness.S3Require(t, r, http.StatusOK)
	tag, err := completionETag(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("HTTP %d ETag headers=%q; XML ETag=%q", r.Code, r.Headers.Values("ETag"), tag)
	return completion{XML: tag, Headers: r.Headers.Values("ETag")}
}

// requireStored requires that the object has the bytes and the ETag of the
// completed upload.
func requireStored(t *testing.T, lab *harness.Lab, payload []byte, etag string) {
	t.Helper()
	get := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, object, nil, nil)
	harness.S3Require(t, get, http.StatusOK)
	if !bytes.Equal(get.Body, payload) || get.Headers.Get("ETag") != etag {
		t.Fatal("stored object payload or ETag differs from completed upload")
	}
}
