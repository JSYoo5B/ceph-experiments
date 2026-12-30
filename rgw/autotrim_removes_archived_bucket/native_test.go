package autotrim_removes_archived_bucket_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "tc-bucket"

// TestAutotrim reports whether a trim by hand removes what an archive zone keeps of a deleted
// bucket.
func TestAutotrim(t *testing.T) {
	// Given an archive zone that has kept a bucket which the normal zone has deleted. A trim in
	// the normal zone does not change this.
	lab := harness.Start(t)
	makeArchive(t, lab)
	client := lab.S3Client(lab.Zone("normal").Gateway)
	send(t, lab, client, http.MethodPut, "", http.StatusOK)
	for i := range 3 {
		send(t, lab, client, http.MethodPut, fmt.Sprintf("/object-%d", i), http.StatusOK)
	}
	waitArchive(t, lab, "the bucket", func(names []string) bool { return slices.Contains(names, bucket) })
	for i := range 3 {
		send(t, lab, client, http.MethodDelete, fmt.Sprintf("/object-%d", i), http.StatusNoContent)
	}
	send(t, lab, client, http.MethodDelete, "", http.StatusNoContent)
	waitArchive(t, lab, "the renamed bucket", func(names []string) bool {
		return !slices.Contains(names, bucket) && slices.ContainsFunc(names, func(name string) bool { return strings.HasPrefix(name, bucket+"-deleted-") })
	})
	kept := instances(t, lab)
	if code := autotrim(t, lab, "normal"); code != 0 || len(kept) == 0 {
		t.Fatalf("control not established: exit status %d in the normal zone, %d instances", code, len(kept))
	}
	if left := instances(t, lab); !slices.Equal(left, kept) {
		t.Fatalf("control not established: the instances changed from %q to %q", kept, left)
	}

	// When an operator runs the trim in the archive zone.
	o := observation{Kept: len(kept), Left: len(kept)}
	for range 5 {
		o.Exit = autotrim(t, lab, "archive")
		left := instances(t, lab)
		t.Logf("exit status %d, instances: %q", o.Exit, left)
		o.Left = len(left)
		if o.Exit != 0 || o.Left != o.Kept {
			break
		}
	}

	// Then an instance of the bucket is gone on an affected version, and all are left on the
	// others.
	lab.Report(judge(o))
}

// makeArchive changes the type of the second zone and restarts its gateway, which reads the
// type when it starts.
func makeArchive(t *testing.T, lab *harness.Lab) {
	t.Helper()
	admin(t, lab, "zone", "modify", "--tier-type", "archive")
	admin(t, lab, "period", "update", "--commit")
	gateway := lab.Zone("archive").Gateway
	timeout := 10 * time.Second
	if err := gateway.Stop(lab.Ctx, &timeout); err != nil {
		t.Fatal(err)
	}
	if err := gateway.Start(lab.Ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := lab.Realm.WaitSyncReady(lab.Ctx, "archive", "normal"); err != nil {
		t.Fatal(err)
	}
}

// admin runs radosgw-admin in the archive zone.
func admin(t *testing.T, lab *harness.Lab, args ...string) string {
	t.Helper()
	return string(harness.RGWAdmin(t, lab.Ctx, lab.Zone("archive").Gateway, args...))
}

func send(t *testing.T, lab *harness.Lab, client harness.S3Client, method, path string, status int) {
	t.Helper()
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, client, "s3", method, "/"+bucket+path, nil, nil), status)
}

// waitArchive waits until the buckets of the archive zone are as expected and the zone has
// synced all metadata.
func waitArchive(t *testing.T, lab *harness.Lab, what string, done func([]string) bool) {
	t.Helper()
	last, err := harness.Poll(lab.Ctx, 4*time.Minute, time.Minute, 2*time.Second, func(context.Context) ([]string, bool, error) {
		names := harness.Decode[[]string](t, admin(t, lab, "metadata", "list", "bucket"))
		return names, done(names) && strings.Contains(admin(t, lab, "sync", "status"), "metadata is caught up with master"), nil
	})
	if err != nil {
		t.Fatalf("condition not established: %s in the archive zone: %q: %v", what, last.Value, err)
	}
}

// instances returns the bucket instances that the archive zone has of the bucket.
func instances(t *testing.T, lab *harness.Lab) []string {
	t.Helper()
	all := harness.Decode[[]string](t, admin(t, lab, "metadata", "list", "bucket.instance"))
	return slices.DeleteFunc(all, func(name string) bool { return !strings.HasPrefix(name, bucket) })
}

// autotrim runs the trim in a zone and returns its exit status.
func autotrim(t *testing.T, lab *harness.Lab, zone string) int {
	t.Helper()
	code, _, err := harness.ExecCombined(lab.Ctx, lab.Zone(zone).Gateway, "radosgw-admin", "bilog", "autotrim")
	if err != nil {
		t.Fatal(err)
	}
	return code
}
