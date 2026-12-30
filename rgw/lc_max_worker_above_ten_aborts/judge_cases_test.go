package lc_max_worker_above_ten_aborts_test

import "testing"

const assertion = "void Thread::create(const char*, size_t): strlen(name) < 16"

func TestFailedAssertion(t *testing.T) {
	for log, want := range map[string]string{
		"/src/common/Thread.cc: In function 'void Thread::create(const char*, size_t)' thread ffff time 1\n/src/common/Thread.cc: 165: FAILED ceph_assert(strlen(name) < 16)\n": assertion,
		"started": "",
	} {
		if got := failedAssertion(log); got != want {
			t.Errorf("%q: got %q, want %q", log, got, want)
		}
	}
}

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		gateway               gateway
		reproduced, wantError bool
	}{
		"it aborted":               {gateway{Assertion: assertion}, true, false},
		"it runs":                  {gateway{Running: true, Workers: `{"rgw_lc_max_worker": "11"}`}, false, false},
		"it runs with ten workers": {gateway{Running: true, Workers: `{"rgw_lc_max_worker": "10"}`}, false, true},
		"it stopped otherwise":     {gateway{}, false, true},
		"another assertion":        {gateway{Assertion: "void f(): x"}, false, true},
		"it runs with a report":    {gateway{Running: true, Workers: `"11"`, Assertion: assertion}, false, true},
	} {
		symptoms, err := judge(c.gateway)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
