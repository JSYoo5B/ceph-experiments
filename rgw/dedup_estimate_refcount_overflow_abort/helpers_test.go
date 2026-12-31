package dedup_estimate_refcount_overflow_abort

import "testing"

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
