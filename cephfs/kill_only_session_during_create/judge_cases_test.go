package kill_only_session_during_create_test

import "testing"

func TestCrashReport(t *testing.T) {
	const assertion = "mds/SessionMap.cc: 1079: FAILED ceph_assert(sessions != 0)\n\n ceph version 17.2.8\n"
	for log, want := range map[string]string{
		assertion + "*** Caught signal (Aborted) **\n": "sessions != 0",
		assertion:              "",
		"mds.0.4 active_start": "",
	} {
		if got := crashReport(log); got != want {
			t.Errorf("%q: got %q, want %q", log, got, want)
		}
	}
}

func TestJudge(t *testing.T) {
	ended, open := kill{1, true, true, true}, kill{1, true, true, false}
	for name, c := range map[string]struct {
		kill                  kill
		mds                   daemon
		reproduced, wantError bool
	}{
		"it runs":                 {ended, daemon{Running: true}, false, false},
		"it aborts":               {open, daemon{Crash: "sessions != 0"}, true, false},
		"it aborts elsewhere":     {open, daemon{Crash: "in"}, false, true},
		"it ends without a crash": {open, daemon{}, false, true},
		"it does not end it":      {open, daemon{Running: true}, false, true},
		"it was not killing":      {kill{1, true, false, true}, daemon{Running: true}, false, true},
		"no create waited":        {kill{1, false, true, true}, daemon{Running: true}, false, true},
		"another session is left": {kill{2, true, true, true}, daemon{Running: true}, false, true},
	} {
		symptoms, err := judge(c.kill, c.mds)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
