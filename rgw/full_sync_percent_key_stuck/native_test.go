package full_sync_percent_key_stuck_test

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// objects is more than one page of a listing.
const objects = 1500

// TestFullSyncPercent reports whether the full sync of a bucket stops after a page
// that ends with a key that has a percent sign.
func TestFullSyncPercent(t *testing.T) {
	// Given two zones and two buckets that are not synchronized while 1500 objects
	// are stored in each. The keys of one bucket have a percent sign.
	lab := harness.Start(t)
	first := lab.S3Client(lab.Zone("first").Gateway)
	fill(t, lab, first, "tc-plain", "obj-")
	fill(t, lab, first, "tc-percent", "obj%-")

	// When the synchronization is turned on, which starts with a full sync.
	control := sync(t, lab, "tc-plain")
	got := sync(t, lab, "tc-percent")

	// Then the second zone of an affected version only gets the first page of the
	// bucket with percent signs, and a fixed one gets all objects.
	lab.Report(judge(control, got))
}

// fill creates a bucket, turns its synchronization off and stores the objects.
func fill(t *testing.T, lab *harness.Lab, zone harness.S3Client, bucket, prefix string) {
	t.Helper()
	put := func(path string) {
		t.Helper()
		harness.S3Require(t, harness.S3Do(t, lab.Ctx, zone, "s3", http.MethodPut, path, nil, nil), http.StatusOK)
	}
	put("/" + bucket)
	if _, err := lab.Realm.WaitSyncReady(lab.Ctx, "second", "first"); err != nil {
		t.Fatalf("condition not established: the second zone does not sync: %v", err)
	}
	admin(t, lab, "first", "bucket", "sync", "disable", "--bucket", bucket)
	for i := range objects {
		put("/" + bucket + "/" + url.PathEscape(fmt.Sprintf("%s%04d", prefix, i)))
	}
	if n := count(t, lab, "first", bucket); n != objects {
		t.Fatalf("condition not established: %s has %d objects in the first zone", bucket, n)
	}
	// Changes from before would still arrive in this time.
	time.Sleep(20 * time.Second)
	if n := count(t, lab, "second", bucket); n != 0 {
		t.Fatalf("condition not established: %s has %d objects in the second zone without synchronization", bucket, n)
	}
}

// sync turns the synchronization of the bucket on and returns the number of its
// objects in the second zone when all are there or none came for two minutes.
func sync(t *testing.T, lab *harness.Lab, bucket string) int {
	t.Helper()
	admin(t, lab, "first", "bucket", "sync", "enable", "--bucket", bucket)
	n, last := 0, time.Now()
	for n < objects && time.Since(last) < 2*time.Minute {
		time.Sleep(2 * time.Second)
		if now := count(t, lab, "second", bucket); now != n {
			n, last = now, time.Now()
		}
	}
	t.Logf("%s: the second zone has %d of %d objects", bucket, n, objects)
	return n
}

// count returns the number of objects that the zone has in the bucket.
func count(t *testing.T, lab *harness.Lab, zone, bucket string) int {
	t.Helper()
	return harness.Decode[struct {
		Usage struct {
			Main struct {
				Objects int `json:"num_objects"`
			} `json:"rgw.main"`
		} `json:"usage"`
	}](t, admin(t, lab, zone, "bucket", "stats", "--bucket", bucket)).Usage.Main.Objects
}

func admin(t *testing.T, lab *harness.Lab, zone string, args ...string) string {
	t.Helper()
	out, err := lab.Realm.ZoneAdmin(lab.Ctx, zone, args...)
	if err != nil {
		t.Fatalf("%q in the zone %s: %v", args, zone, err)
	}
	return string(out)
}
