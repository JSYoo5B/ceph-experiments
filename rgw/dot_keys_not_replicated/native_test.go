package dot_keys_not_replicated_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "/tc-dots"

// TestDotKeys reports whether objects with the keys "." and ".." are missing in
// the other zone.
func TestDotKeys(t *testing.T) {
	// Given two zones that have the same bucket.
	lab := harness.Start(t)
	first, second := lab.S3Client(lab.Zone("first").Gateway), lab.S3Client(lab.Zone("second").Gateway)
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, first, "s3", http.MethodPut, bucket, nil, nil), http.StatusOK)
	if _, err := lab.Realm.WaitSyncReady(lab.Ctx, "second", "first"); err != nil {
		t.Fatalf("condition not established: the second zone does not sync: %v", err)
	}

	// When objects with these keys are stored in the first zone, and one with an
	// ordinary key after them. The client sends the paths as they are.
	for _, key := range []string{".", "..", "ordinary"} {
		harness.S3Require(t, harness.S3Do(t, lab.Ctx, first, "s3", http.MethodPut, bucket+"/"+key, data(key), nil), http.StatusOK)
	}

	// Then the second zone of an affected version only gets the ordinary one, and a
	// fixed one gets all of them. The others have two minutes more.
	here := read(t, lab, first)
	there := waitFor(t, lab, second, func(o objects) bool { return o.Ordinary == http.StatusOK }, 5*time.Minute)
	if there.Ordinary == http.StatusOK {
		there = waitFor(t, lab, second, func(o objects) bool { return o == all }, 2*time.Minute)
	}
	t.Logf("the first zone has %+v and the second %+v", here, there)
	lab.Report(judge(here, there))
}

func data(key string) []byte { return []byte("data of " + key) }

// read gets the three objects from the zone.
func read(t *testing.T, lab *harness.Lab, zone harness.S3Client) objects {
	t.Helper()
	get := func(key string) int {
		r := harness.S3Do(t, lab.Ctx, zone, "s3", http.MethodGet, bucket+"/"+key, nil, nil)
		if r.Code == http.StatusOK && string(r.Body) != string(data(key)) {
			t.Fatalf("the object %q has other data", key)
		}
		return r.Code
	}
	return objects{Dot: get("."), DotDot: get(".."), Ordinary: get("ordinary")}
}

// waitFor reads the objects until done or for bound and returns the last result.
func waitFor(t *testing.T, lab *harness.Lab, zone harness.S3Client, done func(objects) bool, bound time.Duration) objects {
	t.Helper()
	o := read(t, lab, zone)
	for deadline := time.Now().Add(bound); !done(o) && time.Now().Before(deadline); o = read(t, lab, zone) {
		time.Sleep(time.Second)
	}
	return o
}
