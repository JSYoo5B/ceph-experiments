package indexless_bucket_quota_sync_assert_test

import "testing"

const assertion = "uint32_t rgw::num_shards(const rgw::bucket_index_layout&): index.type == BucketIndexType::Normal"

func TestFailedAssertion(t *testing.T) {
	for log, want := range map[string]string{
		"/src/rgw/rgw_bucket_layout.h: In function 'uint32_t rgw::num_shards(const rgw::bucket_index_layout&)' thread ffff time 1\n/src/rgw/rgw_bucket_layout.h: 269: FAILED ceph_assert(index.type == BucketIndexType::Normal)\n": assertion,
		"started": "",
	} {
		if got := failedAssertion(log); got != want {
			t.Errorf("%q: got %q, want %q", log, got, want)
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

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		gateway               gateway
		get                   int
		reproduced, wantError bool
	}{
		"it aborted":                {gateway{Synced: true, Assertion: assertion}, 0, true, false},
		"it runs":                   {gateway{Running: true, Synced: true}, 200, false, false},
		"the thread never ran":      {gateway{Running: true}, 200, false, true},
		"another assertion":         {gateway{Synced: true, Assertion: "void f(): x"}, 0, false, true},
		"it stopped without reason": {gateway{Synced: true}, 0, false, true},
		"the object is lost":        {gateway{Running: true, Synced: true}, 404, false, true},
	} {
		symptoms, err := judge(c.gateway, c.get)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
