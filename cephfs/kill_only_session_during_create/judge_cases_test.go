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
	for name, c := range map[string]struct {
		mds                   daemon
		reproduced, wantError bool
	}{
		"it runs":                 {daemon{Running: true}, false, false},
		"it aborts":               {daemon{Crash: "sessions != 0"}, true, false},
		"it aborts elsewhere":     {daemon{Crash: "in"}, false, true},
		"it ends without a crash": {daemon{}, false, true},
	} {
		symptoms, err := judge(c.mds)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
