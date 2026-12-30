package multidelete_notification_use_after_free_test

import "testing"

const report = "*** Caught signal (Segmentation fault) **\n in thread ffff thread_name:radosgw\n\n 1: a()\n"

func TestCrashReport(t *testing.T) {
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

func TestJudge(t *testing.T) {
	answer := reply{Status: 200, Deleted: objects}
	good := round{answer, 2 * objects, gateway{Running: true}}
	crashed := gateway{Crash: report}
	for name, c := range map[string]struct {
		rounds                []round
		reproduced, wantError bool
	}{
		"all rounds passed":          {[]round{good, good, good}, false, false},
		"it crashed after an answer": {[]round{{answer, 5, crashed}}, true, false},
		"it crashed without one":     {[]round{{reply{Lost: true}, 0, crashed}}, true, false},
		"it crashed later":           {[]round{good, {answer, 0, crashed}}, true, false},
		"it ended without a report":  {[]round{{answer, 0, gateway{}}}, false, true},
		"events are missing":         {[]round{{answer, 5, gateway{Running: true}}}, false, true},
		"an object is left":          {[]round{{reply{Status: 200, Deleted: 1}, 2 * objects, gateway{Running: true}}}, false, true},
		"no request":                 {nil, false, true},
	} {
		symptoms, err := judge(c.rounds)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
