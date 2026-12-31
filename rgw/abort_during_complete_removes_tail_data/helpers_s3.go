package abort_during_complete_removes_tail_data

import (
	"bytes"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "tc-bucket"

// content is the only part of each upload, 5 MiB.
var content = bytes.Repeat([]byte("ceph"), 5<<18)

// startUpload starts a multipart upload and sends its part.
func startUpload(lab *harness.Lab, name string) *harness.S3Upload {
	lab.T.Helper()
	upload := harness.S3StartUpload(lab.T, lab.Ctx, lab.S3, "/"+bucket+"/"+name, nil)
	upload.Part(lab.T, content, nil)
	return upload
}

func sendCompletion(lab *harness.Lab, upload *harness.S3Upload) <-chan int {
	return send(lab, http.MethodPost, upload.URL, upload.Completion())
}

func sendAbort(lab *harness.Lab, upload *harness.S3Upload) <-chan int {
	return send(lab, http.MethodDelete, upload.URL, nil)
}

// noAnswer is the status of a request that got no answer.
const noAnswer = 0

// send sends a request in the background. The channel gets the status of the answer.
func send(lab *harness.Lab, method, path string, body []byte) <-chan int {
	status := make(chan int, 1)
	go func() {
		request, err := http.NewRequestWithContext(lab.Ctx, method, lab.S3.Endpoint+path, bytes.NewReader(body))
		if err != nil {
			lab.T.Error(err)
			status <- noAnswer
			return
		}
		harness.S3Sign(request, lab.S3, body, time.Now().UTC(), "s3")
		response, err := lab.S3.HTTP.Do(request)
		if err != nil {
			lab.T.Logf("%s %s: %v", method, request.URL.Path, err)
			status <- noAnswer
			return
		}
		answer, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		lab.T.Logf("%s %s: status %d %s, %v", method, request.URL.Path, response.StatusCode, harness.S3ErrorCode(answer), err)
		status <- response.StatusCode
	}()
	return status
}

// waitForAnswer returns the status of the answer, or noAnswer if none comes in time.
func waitForAnswer(answer <-chan int, bound time.Duration) int {
	select {
	case status := <-answer:
		return status
	case <-time.After(bound):
		return noAnswer
	}
}

func requireStatus(t *testing.T, request string, got, want int) {
	t.Helper()
	if got != want {
		t.Fatalf("condition not established: the %s has the status %d, want %d", request, got, want)
	}
}

// requireWaited requires that the completion did not end during the pause.
func requireWaited(t *testing.T, completedInPause bool) {
	t.Helper()
	if completedInPause {
		t.Fatal("condition not established: the completion ended while the OSD was paused")
	}
}

// object has the status of a GET request. Right tells whether the answer is the data.
type object struct {
	Status int
	Right  bool
}

var (
	intact      = object{Status: http.StatusOK, Right: true}
	dataMissing = object{Status: http.StatusNotFound}
)

// download reads the object of an upload. A HEAD request must find it.
func download(lab *harness.Lab, upload *harness.S3Upload) object {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodHead, upload.Path, nil, nil), http.StatusOK)
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, upload.Path, nil, nil)
	o := object{Status: r.Code, Right: bytes.Equal(r.Body, content)}
	lab.T.Logf("GET %s: %+v, %d bytes", upload.Path, o, len(r.Body))
	return o
}

func requireIntact(t *testing.T, o object) {
	t.Helper()
	if o != intact {
		t.Fatalf("control not established: the object is not intact: %+v", o)
	}
}
