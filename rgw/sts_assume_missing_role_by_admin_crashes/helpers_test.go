package sts_assume_missing_role_by_admin_crashes

import "testing"

func TestCrashReport(t *testing.T) {
	const segfault = "*** Caught signal (Segmentation fault) **\n in thread ffff thread_name:radosgw\n"
	const abort = "*** Caught signal (Aborted) **\n"
	for log, want := range map[string]struct {
		report     string
		segfaulted bool
	}{
		"started\n" + segfault + " NOTE: a copy of the executable is needed\n": {segfault, true},
		"started\n" + abort: {abort, false},
		"started":           {"", false},
	} {
		got := gateway{Crash: crashReport(log)}
		if got.Crash != want.report || got.segfaulted() != want.segfaulted {
			t.Errorf("%q: got %q, segmentation fault %t", log, got.Crash, got.segfaulted())
		}
	}
}
