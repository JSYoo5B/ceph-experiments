package bucket_name_colon_crashes_radosgw

import (
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// reply is the answer to a request, or Lost if the connection ended without one.
type reply struct {
	Status int
	Code   string
	Lost   bool
}

func (r reply) found() bool { return r.Status == http.StatusOK }

func (r reply) invalidName() bool {
	return r.Status == http.StatusBadRequest && r.Code == "InvalidBucketName"
}

func requireFound(t *testing.T, r reply) {
	t.Helper()
	if !r.found() {
		t.Fatalf("control not established: the location of the bucket: %+v", r)
	}
}

func requireNoSuchBucket(t *testing.T, r reply) {
	t.Helper()
	if r.Status != http.StatusNotFound || r.Code != "NoSuchBucket" {
		t.Fatalf("control not established: the location of a missing bucket: %+v", r)
	}
}

// createBucket creates a bucket that goes with the cluster, because a crashed gateway
// cannot purge it.
func createBucket(lab *harness.Lab, path string) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, path, nil, nil), http.StatusOK)
}

// getLocation sends a signed request for the location of the bucket at path. Unlike
// harness.S3Do it returns a lost connection.
func getLocation(lab *harness.Lab, path string) reply {
	lab.T.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, http.MethodGet, lab.S3.Endpoint+path+"?location", nil)
	if err != nil {
		lab.T.Fatal(err)
	}
	harness.S3Sign(request, lab.S3, nil, time.Now(), "s3")
	response, err := lab.S3.HTTP.Do(request)
	if lab.Ctx.Err() != nil {
		lab.T.Fatal(lab.Ctx.Err())
	}
	if err != nil {
		lab.T.Logf("location of %s: %v", path, err)
		return reply{Lost: true}
	}
	body, err := io.ReadAll(response.Body)
	if err := errors.Join(err, response.Body.Close()); err != nil {
		lab.T.Fatal(err)
	}
	r := reply{Status: response.StatusCode, Code: harness.S3ErrorCode(body)}
	lab.T.Logf("location of %s: %+v", path, r)
	return r
}
