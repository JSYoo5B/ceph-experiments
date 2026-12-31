package kill_only_session_during_create

import "testing"

func TestFailedAssertion(t *testing.T) {
	const assertion = "mds/SessionMap.cc: 1079: FAILED ceph_assert(sessions != 0)\n\n ceph version 17.2.8\n"
	for log, want := range map[string]string{
		assertion + "*** Caught signal (Aborted) **\n": "sessions != 0",
		assertion:              "",
		"mds.0.4 active_start": "",
	} {
		if got := failedAssertion(log); got != want {
			t.Errorf("%q: got %q, want %q", log, got, want)
		}
	}
}
