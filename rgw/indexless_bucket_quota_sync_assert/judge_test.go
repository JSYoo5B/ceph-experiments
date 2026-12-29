package indexless_bucket_quota_sync_assert_test

import (
	"fmt"
	"net/http"
	"strings"
)

// gateway is what the gateway showed after an upload.
type gateway struct {
	Running bool
	// Synced reports whether the quota thread reached the bucket.
	Synced bool
	// Assertion is the first failed assertion in the log, if it has one.
	Assertion string
}

// synced reports whether the log says that the quota thread handles bucket.
// The line names the user, from Squid on as the owner.
func synced(log, bucket string) bool {
	for line := range strings.Lines(log) {
		if strings.Contains(line, "BucketsSyncThread: sync ") && strings.Contains(line, " bucket=:"+bucket+"[") {
			return true
		}
	}
	return false
}

// failedAssertion returns the function and the condition of the first failed
// assertion in the log of a daemon. It is empty without one.
func failedAssertion(log string) string {
	lines := strings.Split(log, "\n")
	for i, line := range lines {
		if _, condition, found := strings.Cut(line, "FAILED ceph_assert("); found {
			function := ""
			if i > 0 {
				_, function, _ = strings.Cut(lines[i-1], "In function '")
				function, _, _ = strings.Cut(function, "'")
			}
			return function + ": " + strings.TrimSuffix(strings.TrimSpace(condition), ")")
		}
	}
	return ""
}

// judge returns the symptom that the gateway aborted because the bucket has no
// index. Without it the quota thread must have reached the bucket, and the
// gateway must run and return the object. get is the status of this GET.
func judge(g gateway, get int) ([]string, error) {
	aborted := strings.Contains(g.Assertion, "num_shards(") && strings.HasSuffix(g.Assertion, "index.type == BucketIndexType::Normal")
	switch {
	case !g.Synced:
		return nil, fmt.Errorf("condition not established: the quota thread did not reach the bucket: %+v", g)
	case !g.Running && aborted && get == 0:
		return []string{"radosgw aborted when the quota thread handled a bucket without an index"}, nil
	case !g.Running || g.Assertion != "" || get != http.StatusOK:
		return nil, fmt.Errorf("the gateway failed in another way: %+v, GET %d", g, get)
	}
	return nil, nil
}
