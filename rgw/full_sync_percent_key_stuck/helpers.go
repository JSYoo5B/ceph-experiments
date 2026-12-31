package full_sync_percent_key_stuck

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

func put(lab *harness.Lab, first harness.S3Client, path string) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, first, "s3", http.MethodPut, path, nil, nil), http.StatusOK)
}

// createBucketWithoutSync creates the bucket in the first zone, waits until the second zone has
// it and turns its synchronization off.
func createBucketWithoutSync(lab *harness.Lab, bucket string) {
	lab.T.Helper()
	put(lab, lab.S3Client(lab.Zone("first").Gateway), "/"+bucket)
	if _, err := lab.Realm.WaitSyncReady(lab.Ctx, "second", "first"); err != nil {
		lab.T.Fatalf("condition not established: the second zone does not sync: %v", err)
	}
	admin(lab, "first", "bucket", "sync", "disable", "--bucket", bucket)
}

// storeObjects stores empty objects whose keys are the prefix and a number.
func storeObjects(lab *harness.Lab, bucket, prefix string, n int) {
	lab.T.Helper()
	first := lab.S3Client(lab.Zone("first").Gateway)
	for i := range n {
		put(lab, first, "/"+bucket+"/"+url.PathEscape(fmt.Sprintf("%s%04d", prefix, i)))
	}
	if got := count(lab, "first", bucket); got != n {
		lab.T.Fatalf("condition not established: %s has %d objects in the first zone, want %d", bucket, got, n)
	}
}

// requireNoneArrived requires that the second zone has no object of the bucket after 20
// seconds. Changes from before the synchronization was turned off would arrive in this time.
func requireNoneArrived(lab *harness.Lab, bucket string) {
	lab.T.Helper()
	time.Sleep(20 * time.Second)
	if n := count(lab, "second", bucket); n != 0 {
		lab.T.Fatalf("condition not established: %s has %d objects in the second zone without synchronization", bucket, n)
	}
}

func enableSync(lab *harness.Lab, bucket string) {
	lab.T.Helper()
	admin(lab, "first", "bucket", "sync", "enable", "--bucket", bucket)
}

// waitArrived returns the number of objects of the bucket in the second zone, once all are
// there or none came for two minutes.
func waitArrived(lab *harness.Lab, bucket string, all int) int {
	lab.T.Helper()
	n, last := 0, time.Now()
	for n < all && time.Since(last) < 2*time.Minute {
		time.Sleep(2 * time.Second)
		if now := count(lab, "second", bucket); now != n {
			n, last = now, time.Now()
		}
	}
	lab.T.Logf("%s: the second zone has %d of %d objects", bucket, n, all)
	return n
}

func requireAllArrived(t *testing.T, n int) {
	t.Helper()
	if n != objects {
		t.Fatalf("control not established: %d of %d objects without a percent sign arrived", n, objects)
	}
}

// count returns the number of objects that the zone has in the bucket.
func count(lab *harness.Lab, zone, bucket string) int {
	lab.T.Helper()
	return harness.Decode[struct {
		Usage struct {
			Main struct {
				Objects int `json:"num_objects"`
			} `json:"rgw.main"`
		} `json:"usage"`
	}](lab.T, admin(lab, zone, "bucket", "stats", "--bucket", bucket)).Usage.Main.Objects
}

func admin(lab *harness.Lab, zone string, args ...string) string {
	lab.T.Helper()
	out, err := lab.Realm.ZoneAdmin(lab.Ctx, zone, args...)
	if err != nil {
		lab.T.Fatalf("%q in the zone %s: %v", args, zone, err)
	}
	return string(out)
}
