package fs_authorize_multi_cap_abort_test

import "testing"

const cause = "newcap.grants.size() == 1"

func TestCrashReport(t *testing.T) {
	report := "MDSAuthCaps.cc: 387: FAILED ceph_assert(" + cause + ")\n ceph version 19.2.0\n"
	if got := crashReport(report + "*** Caught signal (Aborted) **\n"); got != cause {
		t.Errorf("got %q", got)
	}
	if got := crashReport(report); got != "" {
		t.Errorf("got %q without an abort", got)
	}
}

func TestJudge(t *testing.T) {
	up, down := monitor{Running: true}, monitor{Crash: cause}
	for name, c := range map[string]struct {
		reply                 reply
		caps                  string
		mons                  []monitor
		reproduced, wantError bool
	}{
		"it has both paths":       {succeeded, bothPaths, []monitor{up, up, up}, false, false},
		"two aborted":             {reply{}, "", []monitor{down, down, up}, true, false},
		"one aborted, answered":   {succeeded, bothPaths, []monitor{down, up, up}, false, true},
		"it has one path":         {succeeded, "allow rw fsname=tc-a", []monitor{up, up, up}, false, true},
		"no answer without cause": {reply{}, "", []monitor{up, up, up}, false, true},
		"the command failed":      {reply{Answered: true, ExitCode: 22}, "", []monitor{up, up, up}, false, true},
		"another assertion":       {reply{}, "", []monitor{{Crash: "have_pending"}, up, up}, false, true},
		"it stopped":              {reply{}, "", []monitor{{}, up, up}, false, true},
		"a monitor is missing":    {succeeded, bothPaths, []monitor{up, up}, false, true},
	} {
		symptoms, err := judge(c.reply, c.caps, c.mons)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
