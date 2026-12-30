package stretch_bad_mon_location_abort_test

import "testing"

const cause = "osdmap.crush->name_exists(bucket_name)"

func TestCrashReport(t *testing.T) {
	report := "OSDMonitor.cc: 15081: FAILED ceph_assert(" + cause + ")\n ceph version 18.2.7\n"
	if got := crashReport(report + "*** Caught signal (Aborted) **\n"); got != cause {
		t.Errorf("got %q", got)
	}
	if got := crashReport(report); got != "" {
		t.Errorf("got %q without an abort", got)
	}
}

func TestJudge(t *testing.T) {
	up, down := monitor{Running: true}, monitor{Crash: cause}
	running, noAnswer, refused := []monitor{up, up, up, up, up}, reply{}, reply{Answered: true, ExitCode: 22}
	for name, c := range map[string]struct {
		added, status         reply
		mons                  []monitor
		reproduced, wantError bool
	}{
		"all run":                     {succeeded, succeeded, running, false, false},
		"the monitor was refused":     {refused, succeeded, running, false, true},
		"two aborted":                 {succeeded, noAnswer, []monitor{down, down, up, up, up}, true, false},
		"refused, and two aborted":    {refused, noAnswer, []monitor{down, down, up, up, up}, false, true},
		"they aborted before":         {noAnswer, noAnswer, []monitor{down, down, down, up, up}, true, false},
		"one aborted, others answer":  {succeeded, succeeded, []monitor{down, up, up, up, up}, false, true},
		"no answer without an abort":  {succeeded, noAnswer, running, false, true},
		"another assertion":           {succeeded, noAnswer, []monitor{{Crash: "is_readable()"}, up, up, up, up}, false, true},
		"it stopped without a report": {succeeded, noAnswer, []monitor{{}, up, up, up, up}, false, true},
		"a monitor is missing":        {succeeded, succeeded, running[:4], false, true},
	} {
		symptoms, err := judge(c.added, c.status, c.mons)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
