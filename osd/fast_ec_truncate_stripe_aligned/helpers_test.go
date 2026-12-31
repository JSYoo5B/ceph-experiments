package fast_ec_truncate_stripe_aligned

import "testing"

const crash = "*** Caught signal (Aborted) **\n in thread ffff thread_name:tp_osd_tp\n 5: (ECTransaction::WritePlanObj::WritePlanObj(hobject_t const&)+0x1)\n"

func TestCrashReport(t *testing.T) {
	for log, want := range map[string]string{
		"started\n" + crash + " NOTE: a copy of the executable is needed\n": crash,
		"started": "",
	} {
		if got := crashReport(log); got != want {
			t.Errorf("%q: got %q, want %q", log, got, want)
		}
	}
}

func TestOSDs(t *testing.T) {
	up, down := osd{Running: true}, osd{Crash: crash}
	for name, c := range map[string]struct {
		osds            []osd
		aborted, allRun bool
	}{
		"all run":           {[]osd{up, up, up}, false, true},
		"two aborted":       {[]osd{down, up, down}, true, false},
		"one just stopped":  {[]osd{down, {}, up}, false, false},
		"aborted elsewhere": {[]osd{down, {Crash: "*** Caught signal (Aborted) **\n"}, up}, false, false},
		"one started again": {[]osd{down, {Running: true, Crash: crash}, up}, false, false},
	} {
		if abortedInWritePlan(c.osds) != c.aborted || allRun(c.osds) != c.allRun {
			t.Errorf("%s: aborted %t, all run %t", name, abortedInWritePlan(c.osds), allRun(c.osds))
		}
	}
}
