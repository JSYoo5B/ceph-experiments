package bad_trailer_signature_abort

import (
	"io"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const crash = "*** Caught signal (Aborted) **\n in thread ffff thread_name:radosgw\n"

func TestCrashReport(t *testing.T) {
	for log, want := range map[string]string{
		"started\n" + crash + " NOTE: a copy of the executable is needed\n": crash,
		"started": "",
	} {
		if got := crashReport(log); got != want {
			t.Errorf("%q: got %q, want %q", log, got, want)
		}
	}
}

func TestAbortCause(t *testing.T) {
	const thrown = "terminate called after throwing an instance of 'std::system_error'\n  what():  Unknown error 2027\n"
	for log, want := range map[string]string{
		"started\n" + thrown + crash: signatureError,
		"terminate called after throwing an instance of 'std::bad_alloc'\n  what():  std::bad_alloc\n" + crash: "std::bad_alloc: std::bad_alloc",
		"terminate called without an active exception\n" + crash:                                               "",
		"started\n" + crash: "",
		crash + thrown:      "",
		thrown:              "",
	} {
		if got := abortCause(log); got != want {
			t.Errorf("%q: got %q, want %q", log, got, want)
		}
	}
}

// TestChunkedUpload requires that a wrong upload differs from a correct one only
// in the signature of the trailer.
func TestChunkedUpload(t *testing.T) {
	client := harness.S3Client{Endpoint: "http://localhost:1", AccessKey: "access", SecretKey: "test", Region: "default"}
	var bodies, signatures [2]string
	for i, wrong := range []bool{false, true} {
		request, err := chunkedUpload(client, "/bucket/object", []byte("data"), wrong, time.Unix(0, 0))
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Fatal(err)
		}
		if int64(len(body)) != request.ContentLength || !strings.HasPrefix(string(body), "4;chunk-signature=") {
			t.Fatalf("length %d of %q", request.ContentLength, body)
		}
		bodies[i], signatures[i], _ = strings.Cut(string(body), "x-amz-trailer-signature:")
		signatures[i] += request.Header.Get("Authorization")
	}
	if bodies[0] != bodies[1] || signatures[0] == signatures[1] || signatures[0][1:] != signatures[1][1:] {
		t.Errorf("%q and %q, %q and %q", bodies[0], bodies[1], signatures[0], signatures[1])
	}
}
