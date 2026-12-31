package olh_rollback_changes_mtime

import (
	"context"
	"encoding/xml"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "tc-bucket"

// upload writes the key and returns the status of the answer.
func upload(lab *harness.Lab, key string) int {
	lab.T.Helper()
	return harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"/"+key, []byte("data"), nil).Code
}

func requireStatus(t *testing.T, got, want int) {
	t.Helper()
	if got != want {
		t.Fatalf("condition not established: the upload has the status %d, want %d", got, want)
	}
}

// waitUploadStatus uploads the key until the answer has the status. The gateway then has the
// current value of the option.
func waitUploadStatus(lab *harness.Lab, key string, want int) {
	lab.T.Helper()
	last, err := harness.Poll(lab.Ctx, time.Minute, 30*time.Second, time.Second, func(context.Context) (int, bool, error) {
		status := upload(lab, key)
		return status, status == want, nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: uploads of %s have the status %d, want %d: %v", key, last.Value, want, err)
	}
}

// times has the modification time of a version from the object and from the index.
type times struct {
	Object, Index time.Time
}

// readTimes reads the times of the version null, which must be the only one of the key.
func readTimes(lab *harness.Lab, key string) times {
	lab.T.Helper()
	head := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodHead, "/"+bucket+"/"+key+"?versionId=null", nil, nil)
	harness.S3Require(lab.T, head, http.StatusOK)
	object, err := http.ParseTime(head.Headers.Get("Last-Modified"))
	if err != nil {
		lab.T.Fatal(err)
	}
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+bucket+"?prefix="+key+"&versions=", nil, nil)
	harness.S3Require(lab.T, r, http.StatusOK)
	var list struct {
		Version []struct {
			VersionID    string `xml:"VersionId"`
			LastModified time.Time
		}
	}
	if err := xml.Unmarshal(r.Body, &list); err != nil || len(list.Version) != 1 || list.Version[0].VersionID != "null" {
		lab.T.Fatalf("condition not established: the versions of the key (%v): %s", err, r.Body)
	}
	// HeadObject gives whole seconds.
	x := times{Object: object.UTC(), Index: list.Version[0].LastModified.UTC().Truncate(time.Second)}
	lab.T.Logf("%+v", x)
	return x
}

func requireSame(t *testing.T, x times) {
	t.Helper()
	if !x.Object.Equal(x.Index) {
		t.Fatalf("control not established: the times before the failed upload: %+v", x)
	}
}
