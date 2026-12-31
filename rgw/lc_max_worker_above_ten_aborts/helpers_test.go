package lc_max_worker_above_ten_aborts

import "testing"

func TestFailedAssertion(t *testing.T) {
	for log, want := range map[string]string{
		"/src/common/Thread.cc: In function 'void Thread::create(const char*, size_t)' thread ffff time 1\n/src/common/Thread.cc: 165: FAILED ceph_assert(strlen(name) < 16)\n": "void Thread::create(const char*, size_t): strlen(name) < 16",
		"started": "",
	} {
		if got := failedAssertion(log); got != want {
			t.Errorf("%q: got %q, want %q", log, got, want)
		}
	}
}
