package ec_pool_reuses_stale_crush_rule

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
