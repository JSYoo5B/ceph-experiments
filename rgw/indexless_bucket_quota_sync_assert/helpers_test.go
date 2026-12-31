package indexless_bucket_quota_sync_assert

import "testing"

func TestFailedAssertion(t *testing.T) {
	const aboutIndex = "uint32_t rgw::num_shards(const rgw::bucket_index_layout&): index.type == BucketIndexType::Normal"
	for log, want := range map[string]string{
		"/src/rgw/rgw_bucket_layout.h: In function 'uint32_t rgw::num_shards(const rgw::bucket_index_layout&)' thread ffff time 1\n/src/rgw/rgw_bucket_layout.h: 269: FAILED ceph_assert(index.type == BucketIndexType::Normal)\n": aboutIndex,
		"a.cc: In function 'void f()' thread ffff time 1\na.cc: 1: FAILED ceph_assert(x)\n": "void f(): x",
		"started": "",
	} {
		got := failedAssertion(log)
		if got != want {
			t.Errorf("%q: got %q, want %q", log, got, want)
		}
		if about := (gateway{Assertion: got}).assertsIndex(); about != (want == aboutIndex) {
			t.Errorf("%q is about the index: %t", got, about)
		}
	}
}

func TestSynced(t *testing.T) {
	for _, user := range []string{"user", "owner"} {
		log := "20 BucketsSyncThread: start\n20 BucketsSyncThread: sync " + user + "=tc bucket=:tc-indexless[4d.1.2])\n"
		if !synced(log, "tc-indexless") || synced(log, "tc-indexed") {
			t.Errorf("the bucket of the line with %q is not recognized", user)
		}
	}
}
