package multipart_complete_ignores_if_none_match

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "tc-create-only"

func storeObject(lab *harness.Lab, path, data string) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, path, []byte(data), nil), http.StatusOK)
}

func readObject(lab *harness.Lab, path string) string {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, path, nil, nil)
	harness.S3Require(lab.T, r, http.StatusOK)
	return string(r.Body)
}

// result has the answer to an upload and the data that the key has after it.
type result struct {
	Status int
	Error  string
	Data   string
}

// newResult also takes the error of an answer with the status 200, which an error can follow.
func newResult(answer harness.S3Response, data string) result {
	return result{Status: answer.Code, Error: harness.S3ErrorCode(answer.Body), Data: data}
}

func requireResult(t *testing.T, got, want result) {
	t.Helper()
	if got != want {
		t.Fatalf("control not established: the upload has the result %+v, want %+v", got, want)
	}
}
