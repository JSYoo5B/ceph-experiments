package fs_authorize_multi_cap_abort

import "testing"

func TestCrashReport(t *testing.T) {
	report := "MDSAuthCaps.cc: 387: FAILED ceph_assert(" + onePathOnly + ")\n ceph version 19.2.0\n"
	if got := crashReport(report + "*** Caught signal (Aborted) **\n"); got != onePathOnly {
		t.Errorf("got %q", got)
	}
	if got := crashReport(report); got != "" {
		t.Errorf("got %q without an abort", got)
	}
}
