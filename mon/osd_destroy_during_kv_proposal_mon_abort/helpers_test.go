package osd_destroy_during_kv_proposal_mon_abort

import "testing"

func TestCrashReport(t *testing.T) {
	const assertion = "mon/PaxosService.cc: 192: FAILED ceph_assert(have_pending)\n\n ceph version 17.2.8\n"
	for log, want := range map[string]string{
		assertion + "*** Caught signal (Aborted) **\n": "have_pending",
		assertion:             "",
		"mon.a is new leader": "",
	} {
		if got := crashReport(log); got != want {
			t.Errorf("%q: got %q, want %q", log, got, want)
		}
	}
}
