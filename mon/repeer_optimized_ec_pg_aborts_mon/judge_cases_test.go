package repeer_optimized_ec_pg_aborts_mon_test

import (
	"strings"
	"testing"
)

func TestCrashReport(t *testing.T) {
	report := "*** Caught signal (Aborted) **\n in thread 7f thread_name:ms_dispatch\n 5: (OSDMap::pgtemp_undo_primaryfirst(pg_pool_t const&)"
	if got := crashReport("debug 1\n" + report); got != report {
		t.Errorf("got %q", got)
	}
	if got := crashReport("debug pgtemp_undo_primaryfirst"); got != "" {
		t.Errorf("got %q without an abort", got)
	}
	if got := crashReport(report + strings.Repeat("x", 1<<16)); len(got) != 4096 {
		t.Errorf("got %d bytes", len(got))
	}
}

func TestJudge(t *testing.T) {
	up, down := monitor{Running: true}, monitor{Crash: "(OSDMap::pgtemp_undo_primaryfirst(...)"}
	for name, c := range map[string]struct {
		reply                 reply
		mons                  []monitor
		reproduced, wantError bool
	}{
		"all run":                 {succeeded, []monitor{up, up, up}, false, false},
		"two aborted":             {reply{}, []monitor{down, down, up}, true, false},
		"one aborted, answered":   {succeeded, []monitor{down, up, up}, false, true},
		"no answer without cause": {reply{}, []monitor{up, up, up}, false, true},
		"the command failed":      {reply{Answered: true, ExitCode: 22}, []monitor{up, up, up}, false, true},
		"another crash":           {reply{}, []monitor{{Crash: "Paxos::begin"}, up, up}, false, true},
		"it stopped":              {reply{}, []monitor{{}, up, up}, false, true},
		"a monitor is missing":    {succeeded, []monitor{up, up}, false, true},
	} {
		symptoms, err := judge(c.reply, c.mons)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
