package acl_change_not_replicated_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket = "/tc-acl"
	object = bucket + "/object"
	marker = bucket + "/marker"
)

// TestACLChange reports whether an object that was made private in one zone stays
// public in the other.
func TestACLChange(t *testing.T) {
	// Given two zones that both return a public object to everybody.
	lab := harness.Start(t)
	first, second := lab.S3Client(lab.Zone("first").Gateway), lab.S3Client(lab.Zone("second").Gateway)
	put(t, lab, first, bucket, "")
	if _, err := lab.Realm.WaitSyncReady(lab.Ctx, "second", "first"); err != nil {
		t.Fatalf("condition not established: the second zone does not sync: %v", err)
	}
	put(t, lab, first, object, "public-read")
	waitAnonymous(t, lab, second, object, http.StatusOK, 5*time.Minute)

	// When the object is made private in the first zone, and a public object that
	// was stored after this has reached the second zone.
	put(t, lab, first, object+"?acl", "private")
	put(t, lab, first, marker, "public-read")
	waitAnonymous(t, lab, second, marker, http.StatusOK, 5*time.Minute)
	if _, err := lab.Realm.WaitSyncReady(lab.Ctx, "second", "first"); err != nil {
		t.Fatalf("condition not established: the second zone did not catch up: %v", err)
	}

	// Then the second zone of an affected version still returns the object to
	// everybody after another minute, and a fixed one refuses it.
	there := pollAnonymous(lab.Ctx, second, object, http.StatusForbidden, time.Minute)
	here := pollAnonymous(lab.Ctx, first, object, http.StatusForbidden, time.Second)
	owner := harness.S3Do(t, lab.Ctx, second, "s3", http.MethodGet, object, nil, nil).Code
	t.Logf("a GET without credentials has the status %d in the first zone and %d in the second, a GET of the owner %d", here, there, owner)
	lab.Report(judge(here, there, owner))
}

// put sends a PUT of the owner, with a canned ACL unless acl is empty.
func put(t *testing.T, lab *harness.Lab, zone harness.S3Client, path, acl string) {
	t.Helper()
	headers := http.Header{}
	if acl != "" {
		headers.Set("X-Amz-Acl", acl)
	}
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, zone, "s3", http.MethodPut, path, nil, headers), http.StatusOK)
}

func waitAnonymous(t *testing.T, lab *harness.Lab, zone harness.S3Client, path string, want int, bound time.Duration) {
	t.Helper()
	if status := pollAnonymous(lab.Ctx, zone, path, want, bound); status != want {
		t.Fatalf("condition not established: a GET of %s without credentials has the status %d, want %d", path, status, want)
	}
}

// pollAnonymous repeats a GET without credentials until it has the status want,
// at most for bound, and returns the last status.
func pollAnonymous(ctx context.Context, zone harness.S3Client, path string, want int, bound time.Duration) int {
	last, _ := harness.Poll(ctx, bound, 20*time.Second, time.Second, func(probe context.Context) (int, bool, error) {
		request, err := http.NewRequestWithContext(probe, http.MethodGet, zone.Endpoint+path, nil)
		if err != nil {
			return 0, false, err
		}
		response, err := zone.HTTP.Do(request)
		if err != nil {
			return 0, false, nil
		}
		return response.StatusCode, response.StatusCode == want, response.Body.Close()
	})
	return last.Value
}
