package multipart_completion_replay_etag

import (
	"bytes"
	"crypto/md5"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket = "tc-replay-etag"
	object = "/" + bucket + "/object"
)

// etagOf returns the ETag of an object whose only part has the bytes: the MD5 of the MD5 of
// the part, and the number of parts.
func etagOf(payload []byte) string {
	sum := md5.Sum(payload)
	return fmt.Sprintf("\"%x-1\"", md5.Sum(sum[:]))
}

// uploadPart uploads the bytes as the only part of a new upload and returns the signed request
// that completes it.
func uploadPart(lab *harness.Lab, payload []byte) *http.Request {
	lab.T.Helper()
	u := harness.S3StartUpload(lab.T, lab.Ctx, lab.S3, object, nil)
	part := u.Part(lab.T, payload, nil)
	if got := part.Headers.Get("ETag"); got != fmt.Sprintf("\"%x\"", md5.Sum(payload)) {
		lab.T.Fatalf("condition not established: the part has the ETag %q", got)
	}
	body := u.Completion()
	request, err := http.NewRequestWithContext(lab.Ctx, http.MethodPost, lab.S3.Endpoint+u.URL, bytes.NewReader(body))
	if err != nil {
		lab.T.Fatal(err)
	}
	harness.S3Sign(request, lab.S3, body, time.Now().UTC(), "s3")
	return request
}

// completion is where the answer to a CompleteMultipartUpload has the ETag.
type completion struct {
	XML     string
	Headers []string
}

func (c completion) xmlIsEmpty() bool { return c.XML == "" || c.XML == `""` }

func (c completion) headerIs(etag string) bool { return slices.Equal(c.Headers, []string{etag}) }

func (c completion) headerIsEmpty() bool {
	return len(c.Headers) == 0 || c.headerIs("") || c.headerIs(`""`)
}

// complete sends a copy of the signed request. The answer must have the status 200 and a result
// with one ETag element.
func complete(lab *harness.Lab, signed *http.Request) completion {
	lab.T.Helper()
	request := signed.Clone(lab.Ctx)
	body, err := signed.GetBody()
	if err != nil {
		lab.T.Fatal(err)
	}
	request.Body = body
	r := harness.HTTPDo(lab.T, lab.S3.HTTP, request)
	harness.S3Require(lab.T, r, http.StatusOK)
	tag, err := completionETag(r.Body)
	if err != nil {
		lab.T.Fatalf("the answer to the completion: %v", err)
	}
	c := completion{XML: tag, Headers: r.Headers.Values("ETag")}
	lab.T.Logf("completion: %+v", c)
	return c
}

// completionETag returns the ETag in the result of a completion. An empty element is an
// observation. A missing or ambiguous one is not, and neither is an incomplete document or an
// S3 error, which can also follow the status 200.
func completionETag(body []byte) (string, error) {
	var result struct {
		XMLName xml.Name `xml:"CompleteMultipartUploadResult"`
		Tags    []string `xml:"ETag"`
	}
	decoder := xml.NewDecoder(bytes.NewReader(body))
	if err := decoder.Decode(&result); err != nil {
		return "", fmt.Errorf("no result (S3 error %q): %w", harness.S3ErrorCode(body), err)
	}
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if text, ok := token.(xml.CharData); err != nil || !ok || len(bytes.TrimSpace(text)) != 0 {
			return "", fmt.Errorf("content after the result: %v, %v", token, err)
		}
	}
	if len(result.Tags) != 1 {
		return "", fmt.Errorf("expected one ETag, got %d", len(result.Tags))
	}
	return result.Tags[0], nil
}

func requireETag(t *testing.T, c completion, etag string) {
	t.Helper()
	if c.XML != etag {
		t.Fatalf("control not established: the first answer has the ETag %q in its XML, want %q", c.XML, etag)
	}
}

// requireStored requires that the object has the bytes and the ETag.
func requireStored(lab *harness.Lab, payload []byte, etag string) {
	lab.T.Helper()
	get := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, object, nil, nil)
	harness.S3Require(lab.T, get, http.StatusOK)
	if !bytes.Equal(get.Body, payload) || get.Headers.Get("ETag") != etag {
		lab.T.Fatalf("control not established: the object has other bytes or the ETag %q, want %q", get.Headers.Get("ETag"), etag)
	}
}
