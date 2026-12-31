package indexless_bucket_quota_sync_assert

import (
	"net/http"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	// normalIndex and noIndex are the types of a bucket index in the metadata of a bucket.
	normalIndex, noIndex = 0, 1
	// noAnswer stands for the status of a request without an answer.
	noAnswer = 0
)

// createBucket creates a bucket that goes with the cluster, because a gateway that aborted
// cannot purge it.
func createBucket(lab *harness.Lab, bucket string) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket, nil, nil), http.StatusOK)
}

// requireIndexType requires that the bucket has this type of index. Reef refuses "bucket
// stats" for a bucket without an index, so the type comes from the metadata.
func requireIndexType(lab *harness.Lab, bucket string, want int) {
	lab.T.Helper()
	id := harness.Decode[struct {
		Data struct {
			Bucket struct {
				ID string `json:"bucket_id"`
			} `json:"bucket"`
		} `json:"data"`
	}](lab.T, string(harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "metadata", "get", "bucket:"+bucket))).Data.Bucket.ID
	got := harness.Decode[struct {
		Data struct {
			Info struct {
				IndexType *int `json:"index_type"`
			} `json:"bucket_info"`
		} `json:"data"`
	}](lab.T, string(harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "metadata", "get", "bucket.instance:"+bucket+":"+id))).Data.Info.IndexType
	if got == nil || *got != want {
		lab.T.Fatalf("condition not established: the index type of %s is not %d", bucket, want)
	}
}

func upload(lab *harness.Lab, bucket string) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"/object", []byte("data"), nil), http.StatusOK)
}

// get returns the status of a GET of the object, or noAnswer.
func get(lab *harness.Lab, bucket string) int {
	lab.T.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, http.MethodGet, lab.S3.Endpoint+"/"+bucket+"/object", nil)
	if err != nil {
		lab.T.Fatal(err)
	}
	harness.S3Sign(request, lab.S3, nil, time.Now().UTC(), "s3")
	response, err := lab.S3.HTTP.Do(request)
	if lab.Ctx.Err() != nil {
		lab.T.Fatal(lab.Ctx.Err())
	}
	if err != nil {
		lab.T.Logf("GET /%s/object: no answer", bucket)
		return noAnswer
	}
	defer func() { _ = response.Body.Close() }()
	lab.T.Logf("GET /%s/object: %d", bucket, response.StatusCode)
	return response.StatusCode
}
