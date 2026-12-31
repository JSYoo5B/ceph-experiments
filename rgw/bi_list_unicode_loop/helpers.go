package bi_list_unicode_loop

import (
	_ "embed"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// timedOut is the exit code of the timeout command.
const timedOut = 124

// countEntriesProgram runs "radosgw-admin bi list" within bounds and counts the entries.
//
//go:embed count_index_entries.py
var countEntriesProgram string

// listing is what "bi list" printed: all entries and how many of them differ. Ended tells
// whether the command came to its end.
type listing struct {
	Entries  int  `json:"entries"`
	Distinct int  `json:"distinct"`
	Ended    bool `json:"ended"`
}

// createVersionedBucket creates a bucket that goes with the cluster, because a resharding
// that was stopped stands in the way of a purge.
func createVersionedBucket(lab *harness.Lab, bucket string, shards int) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket, nil, nil), http.StatusOK)
	harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "bucket", "reshard", "--bucket", bucket, "--num-shards", strconv.Itoa(shards), "--yes-i-really-mean-it")
	enable := []byte("<VersioningConfiguration><Status>Enabled</Status></VersioningConfiguration>")
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"?versioning", enable, nil), http.StatusOK)
}

// upload stores count objects with the names prefix-0000, prefix-0001 and so on.
func upload(lab *harness.Lab, bucket, prefix string, count int) {
	lab.T.Helper()
	for i := range count {
		path := "/" + bucket + "/" + url.PathEscape(fmt.Sprintf("%s-%04d", prefix, i))
		harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, path, []byte("data"), nil), http.StatusOK)
	}
}

// listIndex lists the index of the bucket. It stops the command after limit entries or two
// minutes.
func listIndex(lab *harness.Lab, bucket string, limit int) listing {
	lab.T.Helper()
	l := harness.Decode[listing](lab.T, lab.Python(countEntriesProgram, bucket, strconv.Itoa(limit), "120"))
	lab.T.Logf("%s: %+v", bucket, l)
	return l
}

// reshard reshards the bucket for at most two minutes and returns the exit code.
func reshard(lab *harness.Lab, bucket string, shards int) int {
	lab.T.Helper()
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Gateway, "timeout", "120", "radosgw-admin", "bucket", "reshard", "--bucket", bucket, "--num-shards", strconv.Itoa(shards), "--yes-i-really-mean-it")
	if err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("resharding of %s: exit code %d\n%s", bucket, code, out[max(0, len(out)-500):])
	return code
}

func requireEachEntryOnce(t *testing.T, l listing, atLeast int) {
	t.Helper()
	if !l.Ended || l.Entries != l.Distinct || l.Distinct < atLeast {
		t.Fatalf("control not established: the listing of the bucket with ASCII names: %+v", l)
	}
}

func requireSuccess(t *testing.T, exitCode int) {
	t.Helper()
	if exitCode != 0 {
		t.Fatalf("control not established: the resharding of the bucket with ASCII names has the exit code %d", exitCode)
	}
}
