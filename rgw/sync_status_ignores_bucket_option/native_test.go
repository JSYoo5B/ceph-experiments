package sync_status_ignores_bucket_option_test

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const missing = "tc-missing"

// TestSyncStatusOfBucket reports whether radosgw-admin answers a question about a missing
// bucket with the state of the zone.
func TestSyncStatusOfBucket(t *testing.T) {
	// Given a zone that replicates another one and does not have the bucket.
	lab := harness.Start(t)
	if a := admin(t, lab, "sync", "status"); !a.aboutZone() {
		t.Fatalf("control not established: the state of the zone: %+v", a)
	}
	if a := admin(t, lab, "bucket", "sync", "status", "--bucket", missing); a.Exit == 0 {
		t.Fatalf("control not established: the state of the missing bucket: %+v", a)
	}

	// When the command for the zone gets the name of the bucket.
	a := admin(t, lab, "sync", "status", "--bucket", missing)

	// Then an affected version prints the state of the zone, and a fixed one refuses.
	lab.Report(judge(a))
}

// admin runs radosgw-admin in the second zone. A failure is an observation.
func admin(t *testing.T, lab *harness.Lab, args ...string) answer {
	t.Helper()
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Zone("second").Gateway, append([]string{"radosgw-admin"}, args...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%q: exit status %d\n%s", args, code, out)
	return answer{code, string(out)}
}
