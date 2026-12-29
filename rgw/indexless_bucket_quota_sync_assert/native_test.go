package indexless_bucket_quota_sync_assert_test

import (
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const indexed, indexless = "tc-indexed", "tc-indexless"

// TestQuotaThreadIndexless reports whether the quota thread aborts the gateway
// after an upload into a bucket without an index.
func TestQuotaThreadIndexless(t *testing.T) {
	// Given a bucket with an index, whose upload the quota thread handles, and a
	// bucket that was made after the placement changed to no index.
	lab := harness.Start(t)
	createBucket(t, lab, indexed, 0)
	upload(t, lab, indexed)
	if g := waitQuotaThread(t, lab, indexed); !g.Running || !g.Synced || g.Assertion != "" {
		t.Fatalf("control not established: the gateway after an upload into the bucket with an index: %+v", g)
	}
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "zone", "placement", "modify", "--placement-id", "default-placement", "--placement-index-type", "indexless")
	restart(t, lab)
	createBucket(t, lab, indexless, 1)

	// When an object is stored in it.
	upload(t, lab, indexless)

	// Then the quota thread of an affected gateway asks for the number of index
	// shards and aborts. Otherwise the gateway runs and returns the object.
	g := waitQuotaThread(t, lab, indexless)
	lab.Report(judge(g, get(t, lab, indexless)))
}

// createBucket creates a bucket and requires that it has this type of index.
// The buckets go with the cluster: a gateway that aborted cannot purge them.
func createBucket(t *testing.T, lab *harness.Lab, bucket string, indexType int) {
	t.Helper()
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket, nil, nil), http.StatusOK)
	// Reef refuses "bucket stats" for a bucket without an index.
	id := harness.Decode[struct {
		Data struct {
			Bucket struct {
				ID string `json:"bucket_id"`
			} `json:"bucket"`
		} `json:"data"`
	}](t, string(harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "metadata", "get", "bucket:"+bucket))).Data.Bucket.ID
	got := harness.Decode[struct {
		Data struct {
			Info struct {
				// Zero is an index, and one is none.
				IndexType *int `json:"index_type"`
			} `json:"bucket_info"`
		} `json:"data"`
	}](t, string(harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "metadata", "get", "bucket.instance:"+bucket+":"+id))).Data.Info.IndexType
	if got == nil || *got != indexType {
		t.Fatalf("condition not established: the index type of %s is not %d", bucket, indexType)
	}
}

func upload(t *testing.T, lab *harness.Lab, bucket string) {
	t.Helper()
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"/object", []byte("data"), nil), http.StatusOK)
}

// get returns the status of a GET of the object, or 0 without an answer.
func get(t *testing.T, lab *harness.Lab, bucket string) int {
	t.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, http.MethodGet, lab.S3.Endpoint+"/"+bucket+"/object", nil)
	if err != nil {
		t.Fatal(err)
	}
	harness.S3Sign(request, lab.S3, nil, time.Now().UTC(), "s3")
	response, err := lab.S3.HTTP.Do(request)
	if err != nil {
		t.Logf("GET /%s/object: no answer", bucket)
		return 0
	}
	defer response.Body.Close()
	t.Logf("GET /%s/object: %d", bucket, response.StatusCode)
	return response.StatusCode
}

func restart(t *testing.T, lab *harness.Lab) {
	t.Helper()
	grace := 10 * time.Second
	if err := lab.Gateway.Stop(lab.Ctx, &grace); err != nil {
		t.Fatal(err)
	}
	if err := lab.Gateway.Start(lab.Ctx); err != nil {
		t.Fatal(err)
	}
	lab.S3 = lab.S3Client(lab.Gateway)
}

// waitQuotaThread waits until the quota thread reached the bucket, at most a
// minute, and then ten seconds, five times its interval.
func waitQuotaThread(t *testing.T, lab *harness.Lab, bucket string) gateway {
	t.Helper()
	var g gateway
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(time.Second) {
		if g = readGateway(t, lab, bucket); g.Synced || !g.Running {
			break
		}
	}
	time.Sleep(10 * time.Second)
	g = readGateway(t, lab, bucket)
	t.Logf("the gateway after the quota thread reached %s: %+v", bucket, g)
	return g
}

func readGateway(t *testing.T, lab *harness.Lab, bucket string) gateway {
	t.Helper()
	state, err := lab.Gateway.State(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	logs, err := lab.Gateway.Logs(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	log, err := io.ReadAll(logs)
	if err := errors.Join(err, logs.Close()); err != nil {
		t.Fatal(err)
	}
	return gateway{Running: state.Running, Synced: synced(string(log), bucket), Assertion: failedAssertion(string(log))}
}
