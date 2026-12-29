package osd_destroy_during_kv_proposal_mon_abort_test

import "testing"

func TestCrashReport(t *testing.T) {
	const assertion = "mon/PaxosService.cc: 192: FAILED ceph_assert(have_pending)\n\n ceph version 17.2.8\n"
	for log, want := range map[string]string{
		assertion + "*** Caught signal (Aborted) **\n": "have_pending",
		assertion:             "",
		"mon.a is new leader": "",
	} {
		if got := crashReport(log); got != want {
			t.Errorf("%q: got %q, want %q", log, got, want)
		}
	}
}

func TestJudge(t *testing.T) {
	ok, late, failed := &reply{}, &reply{Refused: 1}, &reply{Code: -11, Refused: 30}
	for name, c := range map[string]struct {
		replies               replies
		leader                monitor
		reproduced, wantError bool
	}{
		"both succeed":                 {replies{ok, late}, monitor{Running: true}, false, false},
		"they do not meet":             {replies{ok, ok}, monitor{Running: true}, false, true},
		"the destruction fails":        {replies{ok, failed}, monitor{Running: true}, false, true},
		"it aborts":                    {replies{ok, nil}, monitor{Crash: "have_pending"}, true, false},
		"it aborts, and others answer": {replies{ok, ok}, monitor{Crash: "have_pending"}, true, false},
		"it aborts elsewhere":          {replies{ok, nil}, monitor{Crash: "is_active()"}, false, true},
		"it ends without a crash":      {replies{ok, nil}, monitor{}, false, true},
		"the change fails":             {replies{failed, late}, monitor{Running: true}, false, true},
		"the destruction hangs":        {replies{ok, nil}, monitor{Running: true}, false, true},
	} {
		symptoms, err := judge(c.replies, c.leader)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
