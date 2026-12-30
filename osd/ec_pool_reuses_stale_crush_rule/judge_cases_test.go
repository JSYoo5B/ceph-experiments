package ec_pool_reuses_stale_crush_rule_test

import (
	"slices"
	"testing"
)

func TestFailureDomain(t *testing.T) {
	for document, want := range map[string]string{
		`{"steps":[{"op":"set_chooseleaf_tries","num":5},{"op":"take","item":-1},{"op":"chooseleaf_indep","num":0,"type":"host"},{"op":"emit"}]}`: "host",
		`{"steps":[{"op":"take","item":-1},{"op":"choose_indep","num":0,"type":"osd"},{"op":"emit"}]}`:                                            "osd",
		`{"steps":[]}`: "",
		`x`:            "",
	} {
		if got := failureDomain(document); got != want {
			t.Errorf("%s: got %q, want %q", document, got, want)
		}
	}
}

func TestPGStates(t *testing.T) {
	got, err := pgStates(`{"pg_stats":[{"state":"active+clean"},{"state":"incomplete"}]}`)
	if err != nil || !slices.Equal(got, []string{"active+clean", "incomplete"}) {
		t.Errorf("got %q, %v", got, err)
	}
	for _, document := range []string{`{"pg_stats":[]}`, `{}`, `x`, ""} {
		if got, err := pgStates(document); err == nil {
			t.Errorf("%q: got %q", document, got)
		}
	}
}

func TestAllActive(t *testing.T) {
	for name, c := range map[string]struct {
		states []string
		want   bool
	}{
		"all active":     {[]string{"active+clean", "active+undersized"}, true},
		"one incomplete": {[]string{"active+clean", "incomplete"}, false},
		"activating":     {[]string{"creating+activating"}, false},
		"none":           {nil, false},
	} {
		if got := allActive(c.states); got != c.want {
			t.Errorf("%s: %t", name, got)
		}
	}
}

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		pool                  pool
		reproduced, wantError bool
	}{
		"the old rule":               {pool{"host", false, false}, true, false},
		"the new rule":               {pool{"osd", true, true}, false, false},
		"the old rule, but it works": {pool{"host", true, true}, false, true},
		"the new rule, not active":   {pool{"osd", false, false}, false, true},
		"no answer to the write":     {pool{"osd", true, false}, false, true},
		"no rule":                    {pool{}, false, true},
	} {
		symptoms, err := judge(c.pool)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
