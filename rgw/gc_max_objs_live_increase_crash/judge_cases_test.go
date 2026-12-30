package gc_max_objs_live_increase_crash_test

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

func TestTails(t *testing.T) {
	for list, want := range map[string]int{"": 0, "a\nb\n": 2} {
		if got := tails(list); got != want {
			t.Errorf("%q: got %d, want %d", list, got, want)
		}
	}
}

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		gateway               gateway
		reproduced, wantError bool
	}{
		"it crashed":                     {gateway{Tails: 3, Crash: crash}, true, false},
		"it crashed after the deletions": {gateway{Crash: crash}, true, false},
		"it aborted":                     {gateway{Crash: "*** Caught signal (Aborted) **\n (RGWGC::remove()+0x1)\n"}, true, false},
		"it collected everything":        {gateway{Running: true}, false, false},
		"it collected nothing":           {gateway{Running: true, Tails: 3}, false, true},
		"it stopped otherwise":           {gateway{}, false, true},
		"another signal":                 {gateway{Crash: "*** Caught signal (Terminated) **\n (RGWGC::remove()+0x1)\n"}, false, true},
		"it crashed elsewhere":           {gateway{Crash: "*** Caught signal (Segmentation fault) **\n"}, false, true},
		"it runs despite a report":       {gateway{Running: true, Crash: crash}, false, true},
	} {
		symptoms, err := judge(c.gateway)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
