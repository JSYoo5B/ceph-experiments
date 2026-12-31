package archive_zone_object_sync_wipes_bucket_attrs

import (
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket         = "/tc-bucket"
	denyReadPolicy = `{"Version":"2012-10-17","Statement":[{"Effect":"Deny","Principal":{"AWS":["arn:aws:iam:::user/tc-denied"]},"Action":["s3:GetObject"],"Resource":["arn:aws:s3:::tc-bucket/*"]}]}`
	tags           = `<Tagging><TagSet><Tag><Key>tc-key</Key><Value>tc-value</Value></Tag></TagSet></Tagging>`
)

func put(lab *harness.Lab, zone harness.S3Client, path, body string, headers http.Header) {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, zone, "s3", http.MethodPut, path, []byte(body), headers)
	if r.Code != http.StatusOK && r.Code != http.StatusNoContent {
		lab.T.Fatalf("condition not established: PUT %s has the status %d", path, r.Code)
	}
}

func get(lab *harness.Lab, zone harness.S3Client, path string) int {
	lab.T.Helper()
	return harness.S3Do(lab.T, lab.Ctx, zone, "s3", http.MethodGet, path, nil, nil).Code
}

// waitForGet waits until the zone answers a GET of the path with the status 200. A gateway
// also answers 403 to a user that its zone does not have yet.
func waitForGet(lab *harness.Lab, zone harness.S3Client, path string) {
	lab.T.Helper()
	for deadline := time.Now().Add(5 * time.Minute); get(lab, zone, path) != http.StatusOK; time.Sleep(time.Second) {
		if time.Now().After(deadline) {
			lab.T.Fatalf("condition not established: the archive zone does not get %s", path)
		}
	}
}

// bucketState has the status of a GET of the policy and of the tags of the bucket, and of a
// GET of the object by the user that the policy denies.
type bucketState struct{ Policy, Tags, Object int }

var (
	kept = bucketState{Policy: http.StatusOK, Tags: http.StatusOK, Object: http.StatusForbidden}
	lost = bucketState{Policy: http.StatusNotFound, Tags: http.StatusNotFound, Object: http.StatusOK}
)

func readBucket(lab *harness.Lab, zone harness.S3Client, denied user) bucketState {
	lab.T.Helper()
	s := bucketState{
		Policy: get(lab, zone, bucket+"?policy"),
		Tags:   get(lab, zone, bucket+"?tagging"),
		Object: get(lab, as(denied, zone), bucket+"/object"),
	}
	lab.T.Logf("%+v", s)
	return s
}

func requireKept(t *testing.T, s bucketState) {
	t.Helper()
	if s != kept {
		t.Fatalf("control not established: the bucket in the first zone: %+v", s)
	}
}
