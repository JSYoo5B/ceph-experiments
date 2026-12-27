package harness

import (
	"errors"
	"slices"
	"testing"
)

// ownBuckets runs RGWOwnBuckets in a subtest whose creation of failAt fails
// (failAt empty: none fails) and returns the creations attempted and the
// buckets passed to teardown (nil when teardown never ran). The subtest ends
// right after the call, so its cleanups run as they do when a native case
// stops at a failed creation.
func ownBuckets(t *testing.T, failAt string, names ...string) (attempted, tornDown []string) {
	t.Helper()
	create := func(bucket string) error {
		attempted = append(attempted, bucket)
		if bucket == failAt {
			return errors.New("refused")
		}
		return nil
	}
	t.Run("case", func(t *testing.T) {
		err := RGWOwnBuckets(t, create, func(created []string) { tornDown = append([]string{}, created...) }, names...)
		if (err != nil) != (failAt != "") {
			t.Errorf("RGWOwnBuckets error %v with failAt %q", err, failAt)
		}
	})
	return attempted, tornDown
}

func TestOwnBucketsTearsDownOnlyCreatedBucketsAfterAFailedIntermediateCreate(t *testing.T) {
	attempted, tornDown := ownBuckets(t, "b", "a", "b", "c")
	if !slices.Equal(attempted, []string{"a", "b"}) {
		t.Errorf("attempted creations %v, want [a b]: creation must stop at the failed one", attempted)
	}
	if !slices.Equal(tornDown, []string{"a"}) {
		t.Errorf("teardown got %v, want exactly the created bucket [a]", tornDown)
	}
}

func TestOwnBucketsTearsDownEveryCreatedBucket(t *testing.T) {
	if _, tornDown := ownBuckets(t, "", "a", "b"); !slices.Equal(tornDown, []string{"a", "b"}) {
		t.Errorf("teardown got %v, want [a b]", tornDown)
	}
}

func TestOwnBucketsTearsDownNothingAfterAFailedFirstCreate(t *testing.T) {
	if _, tornDown := ownBuckets(t, "a", "a", "b"); tornDown == nil || len(tornDown) != 0 {
		t.Errorf("teardown got %v, want a call with no bucket", tornDown)
	}
}
