package gc_max_objs_live_increase_crash

import "testing"

const crash = "*** Caught signal (Segmentation fault) **\n in thread ffff thread_name:rgw_gc\n 5: (RGWGC::process(bool)+0x1)\n"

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

func TestCrashedInGC(t *testing.T) {
	for name, c := range map[string]struct {
		gateway gateway
		want    bool
	}{
		"segmentation fault":       {gateway{Left: 3, Crash: crash}, true},
		"crash after the deletion": {gateway{Crash: crash}, true},
		"abort":                    {gateway{Crash: "*** Caught signal (Aborted) **\n (RGWGC::remove()+0x1)\n"}, true},
		"no report":                {gateway{}, false},
		"another signal":           {gateway{Crash: "*** Caught signal (Terminated) **\n (RGWGC::remove()+0x1)\n"}, false},
		"crash elsewhere":          {gateway{Crash: "*** Caught signal (Segmentation fault) **\n"}, false},
		"it still runs":            {gateway{Running: true, Crash: crash}, false},
	} {
		if got := c.gateway.crashedInGC(); got != c.want {
			t.Errorf("%s: got %t", name, got)
		}
	}
}
