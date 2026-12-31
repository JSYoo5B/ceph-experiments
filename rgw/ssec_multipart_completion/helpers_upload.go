package ssec_multipart_completion

import (
	"bytes"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/xml"
	"net/http"
	"path"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket = "/tc-ssec-completion"

	algorithmHeader = "X-Amz-Server-Side-Encryption-Customer-Algorithm"
)

// newCustomerKey returns the request headers of a new SSE-C key. Nothing logs them. The key
// is well formed and its MD5 is right, so only a comparison with the stored MD5 can tell it
// from another one.
func newCustomerKey() http.Header {
	key := make([]byte, 32)
	// It never returns an error.
	_, _ = rand.Read(key)
	digest := md5.Sum(key)
	h := http.Header{}
	h.Set(algorithmHeader, "AES256")
	h.Set("X-Amz-Server-Side-Encryption-Customer-Key", base64.StdEncoding.EncodeToString(key))
	h.Set("X-Amz-Server-Side-Encryption-Customer-Key-Md5", base64.StdEncoding.EncodeToString(digest[:]))
	return h
}

// upload is a multipart upload with a single part.
type upload struct {
	*harness.S3Upload
	// Key has the headers of the customer key, or is nil.
	Key  http.Header
	Data []byte
	ETag string
	// SHA256 is the checksum of the part in base64, or empty without one.
	SHA256 string
}

func request(lab *harness.Lab, method, path string, payload []byte, headers http.Header) harness.S3Response {
	lab.T.Helper()
	return harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", method, path, payload, headers)
}

// with returns a copy of the headers of the customer key, if any, with one more header.
func with(key http.Header, name, value string) http.Header {
	h := key.Clone()
	if h == nil {
		h = http.Header{}
	}
	h.Set(name, value)
	return h
}

// startUpload starts the upload of an object that has the name of the case.
func startUpload(lab *harness.Lab, key http.Header, checksum bool) *upload {
	lab.T.Helper()
	object := bucket + "/" + path.Base(lab.T.Name())
	u := &upload{Key: key, Data: bytes.Repeat([]byte("ssec multipart "+object+" payload\n"), 512)}
	headers := key
	if checksum {
		headers = with(key, "X-Amz-Checksum-Algorithm", "SHA256")
		digest := sha256.Sum256(u.Data)
		u.SHA256 = base64.StdEncoding.EncodeToString(digest[:])
	}
	u.S3Upload = harness.S3StartUpload(lab.T, lab.Ctx, lab.S3, object, headers)
	if got := u.Started.Headers.Get(algorithmHeader); key != nil && got != "AES256" {
		lab.T.Fatalf("condition not established: the upload of %s reports the encryption %q", object, got)
	}
	return u
}

// uploadOnlyPart uploads the data with the key and the checksum of the upload.
func uploadOnlyPart(lab *harness.Lab, u *upload) {
	lab.T.Helper()
	headers := u.Key
	if u.SHA256 != "" {
		headers = with(u.Key, "X-Amz-Checksum-Sha256", u.SHA256)
	}
	r := u.Part(lab.T, u.Data, headers)
	u.ETag = r.Headers.Get("ETag")
	if got := r.Headers.Get("X-Amz-Checksum-Sha256"); u.SHA256 != "" && got != u.SHA256 {
		lab.T.Fatalf("condition not established: the part of %s has the checksum %q, want %q", u.Path, got, u.SHA256)
	}
}

// requireChecksumKept requires that the gateway has the part, and that it has a checksum
// exactly if the upload declared one. This decides whether the completion needs the key. The
// answer to the start of the upload has the algorithm, and ListParts has it for the upload or
// has the checksum of the part.
func requireChecksumKept(lab *harness.Lab, u *upload) {
	lab.T.Helper()
	listed := request(lab, http.MethodGet, u.URL, nil, nil)
	harness.S3Require(lab.T, listed, http.StatusOK)
	var parts struct {
		ChecksumAlgorithm string
		Parts             []struct {
			PartNumber     int
			ETag           string
			Size           int
			ChecksumSHA256 string
		} `xml:"Part"`
	}
	if err := xml.Unmarshal(listed.Body, &parts); err != nil || len(parts.Parts) != 1 {
		lab.T.Fatalf("condition not established: the parts of %s: %+v (%v)", u.Path, parts, err)
	}
	declared, part := u.Started.Headers.Get("X-Amz-Checksum-Algorithm"), parts.Parts[0]
	lab.T.Logf("%s: checksum algorithm %q, parts %+v", u.Path, declared, parts)
	if part.PartNumber != 1 || part.ETag != u.ETag || part.Size != len(u.Data) {
		lab.T.Fatalf("condition not established: the part of %s: %+v", u.Path, part)
	}
	kept := declared == "" && parts.ChecksumAlgorithm == ""
	if u.SHA256 != "" {
		kept = declared == "SHA256" && (parts.ChecksumAlgorithm == "" || parts.ChecksumAlgorithm == "SHA256")
	}
	if !kept || part.ChecksumSHA256 != u.SHA256 {
		lab.T.Fatalf("condition not established: the upload of %s has another checksum: algorithm %q, listed %+v", u.Path, declared, parts)
	}
}

// requireObject requires that the object has the data. If the upload was encrypted, a GET
// needs the key.
func requireObject(lab *harness.Lab, u *upload) {
	lab.T.Helper()
	if u.Key != nil {
		if r := request(lab, http.MethodGet, u.Path, nil, nil); r.Code != http.StatusBadRequest {
			lab.T.Fatalf("GET %s without the key answered %d, want 400: the object is not encrypted", u.Path, r.Code)
		}
	}
	r := request(lab, http.MethodGet, u.Path, nil, u.Key)
	harness.S3Require(lab.T, r, http.StatusOK)
	if !bytes.Equal(r.Body, u.Data) {
		lab.T.Fatalf("GET %s: %d bytes that differ from the %d uploaded", u.Path, len(r.Body), len(u.Data))
	}
	if u.Key != nil && r.Headers.Get(algorithmHeader) != "AES256" {
		lab.T.Fatalf("GET %s with the key does not report the encryption", u.Path)
	}
}

func requireNoObject(lab *harness.Lab, u *upload) {
	lab.T.Helper()
	if r := request(lab, http.MethodHead, u.Path, nil, u.Key); r.Code != http.StatusNotFound {
		lab.T.Fatalf("HEAD %s after a refused completion answered %d, want 404", u.Path, r.Code)
	}
}
