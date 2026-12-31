package multidelete_notification_use_after_free

import "testing"

func TestCrashReport(t *testing.T) {
	const report = "*** Caught signal (Segmentation fault) **\n in thread ffff thread_name:radosgw\n\n 1: a()\n"
	for log, want := range map[string]string{
		"start\n" + report + " NOTE: a copy of the executable is needed\n": report,
		"start\n": "",
	} {
		if got := crashReport(log); got != want {
			t.Errorf("%q: got %q", log, got)
		}
	}
}

func TestCountEvents(t *testing.T) {
	if got := countEvents("first round-0-1\nsecond round-0-1\nfirst round-1-1\nfirst single\n", "round-0"); got != 2 {
		t.Errorf("got %d", got)
	}
}
