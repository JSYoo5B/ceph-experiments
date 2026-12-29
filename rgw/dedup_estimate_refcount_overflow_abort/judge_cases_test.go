package dedup_estimate_refcount_overflow_abort_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"the count overflows":     {observation{Crash: "val.count > 1"}, true, false},
		"the estimate ends":       {observation{Running: true, Ended: true, Loaded: many}, false, false},
		"the estimate hangs":      {observation{Running: true, Loaded: few}, false, true},
		"another assertion fails": {observation{Crash: "r == 0"}, false, true},
		"the gateway only stops":  {observation{}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}

func TestCrashReport(t *testing.T) {
	const assertion = "rgw_dedup_table.cc: 140: FAILED ceph_assert(val.count > 1)\n"
	for log, want := range map[string]string{
		assertion + " 1: (a)\n*** Caught signal (Aborted) **\n": "val.count > 1",
		assertion:                "",
		"starting the gateway\n": "",
	} {
		if got := crashReport(log); got != want {
			t.Errorf("%q: got %q", log, got)
		}
	}
}
