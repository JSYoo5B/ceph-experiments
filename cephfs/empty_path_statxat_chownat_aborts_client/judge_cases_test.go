package empty_path_statxat_chownat_aborts_client_test

import (
	"slices"
	"syscall"
	"testing"
)

func TestJudge(t *testing.T) {
	stat, chown := call{Operation: "statxat"}, call{Operation: "chownat", Owner: owner}
	emptyStat, emptyChown := call{Operation: "statxat", Empty: true}, call{Operation: "chownat", Empty: true, Owner: owner}
	abortedStat := call{Operation: "statxat", Empty: true, Signal: syscall.SIGABRT}
	abortedChown := call{Operation: "chownat", Empty: true, Signal: syscall.SIGABRT}
	good := []call{stat, chown, emptyStat, emptyChown}
	with := func(i int, c call) []call {
		calls := slices.Clone(good)
		calls[i] = c
		return calls
	}
	for name, c := range map[string]struct {
		calls                 []call
		reproduced, wantError bool
	}{
		"both aborted":            {[]call{stat, chown, abortedStat, abortedChown}, true, false},
		"both succeeded":          {good, false, false},
		"an error is an answer":   {with(3, call{Operation: "chownat", Empty: true, Result: -2}), false, false},
		"only one aborted":        {with(2, abortedStat), false, true},
		"another signal":          {with(2, call{Operation: "statxat", Empty: true, Signal: syscall.SIGSEGV}), false, true},
		"a success without owner": {with(3, call{Operation: "chownat", Empty: true}), false, true},
		"a control failed":        {with(0, call{Operation: "statxat", Result: -2}), false, true},
		"a control aborted":       {with(1, call{Operation: "chownat", Signal: syscall.SIGABRT}), false, true},
		"a call is missing":       {good[:3], false, true},
		"another order":           {[]call{chown, stat, emptyStat, emptyChown}, false, true},
	} {
		symptoms, err := judge(c.calls)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
