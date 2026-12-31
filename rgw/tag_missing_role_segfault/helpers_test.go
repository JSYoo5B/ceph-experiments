package tag_missing_role_segfault

import "testing"

func TestCrashReport(t *testing.T) {
	const crash = "*** Caught signal (Segmentation fault) **\n in thread ffff thread_name:radosgw\n 1: (frame)\n"
	for log, want := range map[string]string{
		"started\n" + crash + " NOTE: a copy of the executable is needed\n": crash,
		crash:     crash,
		"started": "",
		"":        "",
	} {
		if got := crashReport(log); got != want {
			t.Errorf("%q: got %q, want %q", log, got, want)
		}
	}
}
