package stretch_bad_mon_location_abort

import "testing"

func TestCrashReport(t *testing.T) {
	const cause = "osdmap.crush->name_exists(bucket_name)"
	report := "OSDMonitor.cc: 15081: FAILED ceph_assert(" + cause + ")\n ceph version 18.2.7\n"
	if got := crashReport(report + "*** Caught signal (Aborted) **\n"); got != cause {
		t.Errorf("got %q", got)
	}
	if got := crashReport(report); got != "" {
		t.Errorf("got %q without an abort", got)
	}
}
