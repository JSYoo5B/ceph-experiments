package empty_sse_header

import (
	"cmp"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	encryptionHeader = "X-Amz-Server-Side-Encryption"
	key              = "key"
)

// encryption returns the headers of a request with the algorithm, if there is one.
func encryption(algorithm []string) http.Header {
	if algorithm == nil {
		return nil
	}
	return http.Header{encryptionHeader: algorithm}
}

// requireHeaderSent sends the header with the client of the test to a local listener. The
// header must arrive with its value and be signed, or not at all without an algorithm. A
// client that drops an empty header would say nothing about the gateway.
func requireHeaderSent(lab *harness.Lab, algorithm []string) {
	lab.T.Helper()
	received := make(chan http.Header, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received <- r.Header.Clone()
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	local := lab.S3
	local.Endpoint = server.URL
	harness.S3Do(lab.T, lab.Ctx, local, "s3", http.MethodPut, "/wire/key", []byte("wire"), encryption(algorithm))
	header := <-received
	_, signedHeaders, _ := strings.Cut(header.Get("Authorization"), "SignedHeaders=")
	signedHeaders, _, _ = strings.Cut(signedHeaders, ",")
	signed := slices.Contains(strings.Split(signedHeaders, ";"), strings.ToLower(encryptionHeader))
	if !slices.Equal(header[encryptionHeader], algorithm) || signed != (algorithm != nil) {
		lab.T.Fatalf("condition not established: the client sent %s = %q, signed %t, want %q", encryptionHeader, header[encryptionHeader], signed, algorithm)
	}
}

// requireNoDefaultEncryption requires that no default encryption of the bucket can explain a
// result.
func requireNoDefaultEncryption(lab *harness.Lab, bucket string) {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+bucket+"?encryption", nil, nil)
	if code := harness.S3ErrorCode(r.Body); r.Code != http.StatusNotFound || code != "ServerSideEncryptionConfigurationNotFoundError" {
		lab.T.Fatalf("condition not established: bucket %s has a default encryption (status %d %s)", bucket, r.Code, code)
	}
}

// answer is the answer to a PUT request. Code and Message are those of the S3 error.
type answer struct {
	Status                int
	Code, Message         string
	Encryption, VersionID string
}

func put(lab *harness.Lab, bucket, data string, algorithm []string) answer {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"/"+key, []byte(data), encryption(algorithm))
	a := answer{Status: r.Code, Encryption: r.Headers.Get(encryptionHeader), VersionID: r.Headers.Get("X-Amz-Version-Id")}
	if r.Code != http.StatusOK {
		var failure struct {
			XMLName xml.Name `xml:"Error"`
			Code    string   `xml:"Code"`
			Message string   `xml:"Message"`
		}
		if err := xml.Unmarshal(r.Body, &failure); err != nil {
			lab.T.Fatalf("PUT to %s: status %d without an S3 error: %v", bucket, r.Code, err)
		}
		a.Code, a.Message = failure.Code, failure.Message
	}
	lab.T.Logf("PUT to %s with the algorithm %q: %+v", bucket, algorithm, a)
	return a
}

// putFirstVersion stores the only version of the key.
func putFirstVersion(lab *harness.Lab, bucket, data string) {
	lab.T.Helper()
	a := put(lab, bucket, data, nil)
	got := readKey(lab, bucket)
	if a.Status != http.StatusOK || a.VersionID == "" || a.VersionID == noVersion || !got.isPlainPut(content{}, data, a.VersionID) {
		lab.T.Fatalf("condition not established: the first version: %+v, the key has %+v", a, got)
	}
}

// content is what a bucket has under the key. Exists is false if a GET request answers
// NoSuchKey.
type content struct {
	Exists                            bool
	Data, ETag, Encryption, VersionID string
	Versions                          []version
	Markers                           []version
}

type version struct {
	VersionID string `xml:"VersionId"`
	IsLatest  bool   `xml:"IsLatest"`
}

// noVersion is the version ID in the listing of a bucket without versioning.
const noVersion = "null"

// readKey reads the key and lists its versions with new requests.
func readKey(lab *harness.Lab, bucket string) content {
	lab.T.Helper()
	var c content
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+bucket+"/"+key, nil, nil)
	switch {
	case r.Code == http.StatusOK:
		c = content{Exists: true, Data: string(r.Body), ETag: r.Headers.Get("ETag"), Encryption: r.Headers.Get(encryptionHeader), VersionID: r.Headers.Get("X-Amz-Version-Id")}
	case r.Code != http.StatusNotFound || harness.S3ErrorCode(r.Body) != "NoSuchKey":
		lab.T.Fatalf("GET from %s: status %d %s", bucket, r.Code, harness.S3ErrorCode(r.Body))
	}
	r = harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+bucket+"?versions&prefix="+key, nil, nil)
	harness.S3Require(lab.T, r, http.StatusOK)
	var listing struct {
		IsTruncated bool      `xml:"IsTruncated"`
		Versions    []version `xml:"Version"`
		Markers     []version `xml:"DeleteMarker"`
	}
	if err := xml.Unmarshal(r.Body, &listing); err != nil || listing.IsTruncated {
		lab.T.Fatalf("versions in %s: truncated %t, %v", bucket, listing.IsTruncated, err)
	}
	c.Versions, c.Markers = listing.Versions, listing.Markers
	lab.T.Logf("%s has %+v", bucket, c)
	return c
}

func (c content) equal(other content) bool {
	return c.Exists == other.Exists && c.Data == other.Data && c.ETag == other.ETag &&
		c.Encryption == other.Encryption && c.VersionID == other.VersionID &&
		slices.Equal(c.Versions, other.Versions) && slices.Equal(c.Markers, other.Markers)
}

// isPlainPut tells whether c is what a PUT of the data without encryption leaves of before. The
// data is the latest version, with the ID that the answer to the PUT has, and all earlier
// versions are still there.
func (c content) isPlainPut(before content, data, versionID string) bool {
	id := cmp.Or(versionID, noVersion)
	if !c.Exists || c.Data != data || c.Encryption != "" || cmp.Or(c.VersionID, noVersion) != id {
		return false
	}
	if len(c.Markers) != 0 || len(c.Versions) != len(before.Versions)+1 || !slices.Contains(c.Versions, version{id, true}) {
		return false
	}
	for _, old := range before.Versions {
		// A bucket with versions gives each PUT an ID of its own.
		if id == noVersion || id == old.VersionID || !slices.Contains(c.Versions, version{old.VersionID, false}) {
			return false
		}
	}
	return true
}

// requireControl requires that the object was stored without encryption, or refused as invalid
// with a message if wantRefused is set.
func requireControl(t *testing.T, stored, refused, wantRefused bool, a answer) {
	t.Helper()
	if stored == wantRefused || refused != wantRefused || wantRefused && a.Message == "" {
		t.Fatalf("control not established: the request was stored %t, refused %t: %+v", stored, refused, a)
	}
}
