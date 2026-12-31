package bad_trailer_signature_abort

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket  = "/tc-trailer"
	payload = "the payload of the upload"

	signedTrailer = "STREAMING-AWS4-HMAC-SHA256-PAYLOAD-TRAILER"
)

// The signature of the trailer of an upload.
const correctTrailer, wrongTrailer = false, true

// reply is the answer to a request, or Lost if the connection ended without
// one.
type reply struct {
	Status int
	// Code is the S3 error code of a refused request, and Body the body of a
	// successful one.
	Code, Body string
	Lost       bool
}

// createBucket creates the bucket. It goes with the cluster: an aborted gateway cannot
// purge it.
func createBucket(lab *harness.Lab) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket, nil, nil), http.StatusOK)
}

// upload stores payload in one signed chunk with a signed trailer.
func upload(lab *harness.Lab, object string, wrong bool) reply {
	lab.T.Helper()
	request, err := chunkedUpload(lab.S3, bucket+object, []byte(payload), wrong, time.Now())
	if err != nil {
		lab.T.Fatal(err)
	}
	return send(lab, request)
}

func get(lab *harness.Lab, object string) reply {
	lab.T.Helper()
	request, err := http.NewRequest(http.MethodGet, lab.S3.Endpoint+bucket+object, nil)
	if err != nil {
		lab.T.Fatal(err)
	}
	harness.S3Sign(request, lab.S3, nil, time.Now(), "s3")
	return send(lab, request)
}

func send(lab *harness.Lab, request *http.Request) reply {
	lab.T.Helper()
	name := request.Method + " " + request.URL.Path
	response, err := lab.S3.HTTP.Do(request.WithContext(lab.Ctx))
	if lab.Ctx.Err() != nil {
		lab.T.Fatal(lab.Ctx.Err())
	}
	if err != nil {
		lab.T.Logf("%s: %v", name, err)
		return reply{Lost: true}
	}
	body, err := io.ReadAll(response.Body)
	if err := errors.Join(err, response.Body.Close()); err != nil {
		lab.T.Fatal(err)
	}
	r := reply{Status: response.StatusCode}
	if r.Status == http.StatusOK {
		r.Body = string(body)
	} else {
		r.Code = harness.S3ErrorCode(body)
	}
	lab.T.Logf("%s: %+v", name, r)
	return r
}

func requireStatus(t *testing.T, got reply, want int) {
	t.Helper()
	if got.Status != want {
		t.Fatalf("control not established: the upload with a correct trailer: %+v, want the status %d", got, want)
	}
}

func requireReply(t *testing.T, got, want reply) {
	t.Helper()
	if got != want {
		t.Fatalf("control not established: the object with a correct trailer: %+v, want %+v", got, want)
	}
}

// chunkedUpload returns a PUT of payload in one signed chunk, followed by the
// empty last chunk and a signed trailer with the CRC-32 checksum. With wrong set
// the signature of the trailer has another first digit, and everything else is
// correct.
func chunkedUpload(client harness.S3Client, path string, payload []byte, wrong bool, now time.Time) (*http.Request, error) {
	endpoint, err := url.Parse(client.Endpoint)
	if err != nil {
		return nil, err
	}
	stamp, day := now.UTC().Format("20060102T150405Z"), now.UTC().Format("20060102")
	scope := day + "/" + client.Region + "/s3/aws4_request"
	key := []byte("AWS4" + client.SecretKey)
	for _, part := range []string{day, client.Region, "s3", "aws4_request"} {
		key = mac(key, part)
	}
	sign := func(lines ...string) string { return hex.EncodeToString(mac(key, strings.Join(lines, "\n"))) }

	names := "content-encoding;host;x-amz-content-sha256;x-amz-date;x-amz-decoded-content-length;x-amz-trailer"
	canonical := strings.Join([]string{
		http.MethodPut, path, "",
		"content-encoding:aws-chunked",
		"host:" + endpoint.Host,
		"x-amz-content-sha256:" + signedTrailer,
		"x-amz-date:" + stamp,
		"x-amz-decoded-content-length:" + strconv.Itoa(len(payload)),
		"x-amz-trailer:x-amz-checksum-crc32",
		"", names, signedTrailer,
	}, "\n")
	seed := sign("AWS4-HMAC-SHA256", stamp, scope, digest([]byte(canonical)))
	chunk := sign("AWS4-HMAC-SHA256-PAYLOAD", stamp, scope, seed, digest(nil), digest(payload))
	last := sign("AWS4-HMAC-SHA256-PAYLOAD", stamp, scope, chunk, digest(nil), digest(nil))
	checksum := "x-amz-checksum-crc32:" + base64.StdEncoding.EncodeToString(binary.BigEndian.AppendUint32(nil, crc32.ChecksumIEEE(payload)))
	trailer := sign("AWS4-HMAC-SHA256-TRAILER", stamp, scope, last, digest([]byte(checksum+"\n")))
	if wrong {
		first := "0"
		if trailer[0] == '0' {
			first = "1"
		}
		trailer = first + trailer[1:]
	}

	var body bytes.Buffer
	fmt.Fprintf(&body, "%x;chunk-signature=%s\r\n%s\r\n", len(payload), chunk, payload)
	fmt.Fprintf(&body, "0;chunk-signature=%s\r\n%s\r\nx-amz-trailer-signature:%s\r\n\r\n", last, checksum, trailer)
	request, err := http.NewRequest(http.MethodPut, client.Endpoint+path, &body)
	if err != nil {
		return nil, err
	}
	for name, value := range map[string]string{
		"Content-Encoding":             "aws-chunked",
		"X-Amz-Content-Sha256":         signedTrailer,
		"X-Amz-Date":                   stamp,
		"X-Amz-Decoded-Content-Length": strconv.Itoa(len(payload)),
		"X-Amz-Trailer":                "x-amz-checksum-crc32",
		"Authorization":                "AWS4-HMAC-SHA256 Credential=" + client.AccessKey + "/" + scope + ", SignedHeaders=" + names + ", Signature=" + seed,
	} {
		request.Header.Set(name, value)
	}
	return request, nil
}

func mac(key []byte, value string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(value))
	return h.Sum(nil)
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
