package ssec_multipart_completion

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// completion is the answer to CompleteMultipartUpload. A refusal has an error code and a
// message, also if the error came after the status 200.
type completion struct {
	Status        int
	Completed     bool
	Code, Message string
	// SHA256 is the checksum of the completed object.
	SHA256 string
}

// algorithmMissing is the refusal of a request that lacks the algorithm of the encryption.
var algorithmMissing = completion{
	Status: http.StatusBadRequest, Code: "InvalidArgument",
	Message: "Requests specifying Server Side Encryption with Customer provided keys must provide a valid encryption algorithm.",
}

// complete completes the upload with the headers of the key, if any. It aborts an upload
// that the gateway did not complete.
func complete(lab *harness.Lab, u *upload, key http.Header) completion {
	lab.T.Helper()
	document := "<CompleteMultipartUpload><Part><PartNumber>1</PartNumber><ETag>" + u.ETag + "</ETag>"
	if u.SHA256 != "" {
		document += "<ChecksumSHA256>" + u.SHA256 + "</ChecksumSHA256>"
	}
	document += "</Part></CompleteMultipartUpload>"
	r := request(lab, http.MethodPost, u.URL, []byte(document), key)
	got, err := parseCompletion(r.Code, r.Body)
	lab.T.Logf("completion of %s: %+v", u.Path, got)
	if err != nil {
		harness.S3Require(lab.T, request(lab, http.MethodDelete, u.URL, nil, nil), http.StatusNoContent, http.StatusNotFound)
		lab.T.Fatalf("completion of %s: %v", u.Path, err)
	}
	if !got.Completed {
		harness.S3Require(lab.T, request(lab, http.MethodDelete, u.URL, nil, nil), http.StatusNoContent)
	}
	return got
}

// parseCompletion reads the answer to CompleteMultipartUpload. A status 200 that comes with
// neither a result nor an error is an error.
func parseCompletion(status int, body []byte) (completion, error) {
	got := completion{Status: status}
	var document struct {
		XMLName        xml.Name
		Code, Message  string
		ETag           string
		ChecksumSHA256 string
	}
	err := xml.Unmarshal(body, &document)
	switch {
	case err == nil && document.XMLName.Local == "Error":
		got.Code, got.Message = document.Code, document.Message
	case status != http.StatusOK:
	case err == nil && document.XMLName.Local == "CompleteMultipartUploadResult" && document.ETag != "":
		got.Completed, got.SHA256 = true, document.ChecksumSHA256
	default:
		return got, fmt.Errorf("the status 200 comes with neither a result nor an error: %q (%v)", body, err)
	}
	return got, nil
}

// requireCompleted also requires the checksum of the object, if the upload has one.
func requireCompleted(t *testing.T, c completion, u *upload) {
	t.Helper()
	if !c.Completed {
		t.Fatalf("control not established: the completion of %s is refused: %+v", u.Path, c)
	}
	if u.SHA256 == "" {
		return
	}
	if want := compositeSHA256(t, u.SHA256); c.SHA256 != want {
		t.Fatalf("control not established: %s has the checksum %q, want %q", u.Path, c.SHA256, want)
	}
}

func requireRefused(t *testing.T, c completion, message string) {
	t.Helper()
	if c.Status != http.StatusBadRequest || c.Code != "InvalidArgument" || !strings.Contains(c.Message, message) {
		t.Fatalf("control not established: the completion is not refused with 400 InvalidArgument and %q: %+v", message, c)
	}
}

// compositeSHA256 is the checksum of an object with one part: the SHA-256 of the binary
// checksum of the part, with the number of parts.
func compositeSHA256(t *testing.T, part string) string {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(part)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(raw)
	return base64.StdEncoding.EncodeToString(digest[:]) + "-1"
}
