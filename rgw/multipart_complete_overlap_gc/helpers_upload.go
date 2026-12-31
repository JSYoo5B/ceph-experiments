package multipart_complete_overlap_gc

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket          = "tc-bucket"
	parts, partSize = 2, 5 << 20
)

// content is the data of each upload. Its parts differ.
var content = func() []byte {
	data := make([]byte, parts*partSize)
	for i := range data {
		data[i] = byte((i*37+1)%251 + 1)
	}
	return data
}()

// startUpload starts an upload and sends its parts.
func startUpload(lab *harness.Lab, key string) *harness.S3Upload {
	lab.T.Helper()
	u := harness.S3StartUpload(lab.T, lab.Ctx, lab.S3, "/"+bucket+"/"+key, nil)
	for n := range parts {
		u.Part(lab.T, content[n*partSize:(n+1)*partSize], nil)
	}
	return u
}

// answer is the answer to a request. The status is 0 if there is none.
type answer struct {
	status int
	body   string
}

// isInProgress tells whether the gateway refused a completion because it found the lock of
// another one.
func (a answer) isInProgress() bool {
	return strings.Contains(a.body, "This multipart completion is already in progress")
}

func requireStatus(t *testing.T, got, want int) {
	t.Helper()
	if got != want {
		t.Fatalf("control not established: the completion has the status %d, want %d", got, want)
	}
}

// completion is a request in the background that completes an upload.
type completion struct {
	done chan struct{}
	// answer is only there after done.
	answer answer
}

// wait returns the answer as soon as it is there.
func (c *completion) wait() answer {
	<-c.done
	return c.answer
}

// endsWithin tells whether the answer comes in this time.
func (c *completion) endsWithin(d time.Duration) bool {
	select {
	case <-c.done:
		return true
	default:
	}
	select {
	case <-c.done:
		return true
	case <-time.After(d):
		return false
	}
}

func sendCompletion(lab *harness.Lab, u *harness.S3Upload) *completion {
	c := &completion{done: make(chan struct{})}
	document := u.Completion()
	go func() {
		defer close(c.done)
		request, err := http.NewRequestWithContext(lab.Ctx, http.MethodPost, lab.S3.Endpoint+u.URL, bytes.NewReader(document))
		if err != nil {
			lab.T.Error(err)
			return
		}
		harness.S3Sign(request, lab.S3, document, time.Now().UTC(), "s3")
		response, err := lab.S3.HTTP.Do(request)
		if err != nil {
			lab.T.Logf("the completion of %s: %v", u.Path, err)
			return
		}
		body, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		lab.T.Logf("the completion of %s: status %d, %v: %s", u.Path, response.StatusCode, err, body)
		c.answer = answer{response.StatusCode, string(body)}
	}()
	return c
}

// collectGarbage runs the garbage collection until nothing is left for it.
func collectGarbage(lab *harness.Lab) {
	lab.T.Helper()
	ctx, cancel := context.WithTimeout(lab.Ctx, 2*time.Minute)
	defer cancel()
	for left := []any{nil}; len(left) > 0; time.Sleep(time.Second) {
		_, err := lab.Gateway.Admin(ctx, "gc", "process", "--include-all")
		if err != nil {
			lab.T.Fatalf("condition not established: %d entries left for the garbage collection: %v", len(left), err)
		}
		out, err := lab.Gateway.Admin(ctx, "gc", "list", "--include-all")
		if err != nil {
			lab.T.Fatalf("condition not established: the list of the garbage collection: %v", err)
		}
		left = harness.Decode[[]any](lab.T, string(out))
	}
}

// object is the answer to a download. Right tells whether it has the data.
type object struct {
	Status int
	Right  bool
}

var intact = object{Status: http.StatusOK, Right: true}

// download reads the object, which a HEAD request must find.
func download(lab *harness.Lab, u *harness.S3Upload) object {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodHead, u.Path, nil, nil), http.StatusOK)
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, u.Path, nil, nil)
	return object{Status: r.Code, Right: bytes.Equal(r.Body, content)}
}

func requireIntact(t *testing.T, o object) {
	t.Helper()
	if o != intact {
		t.Fatalf("control not established: the download: %+v", o)
	}
}
