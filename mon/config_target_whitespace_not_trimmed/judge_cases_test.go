package config_target_whitespace_not_trimmed_test

import (
	"slices"
	"testing"
)

func TestSections(t *testing.T) {
	got := sections([]entry{{"global", "fsid", "x"}, {spaced, option, value}, {"mon", option, value}})
	if !slices.Equal(got, []string{spaced, "mon"}) {
		t.Errorf("got %q", got)
	}
}

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		o                     observation
		reproduced, wantError bool
	}{
		"another target":               {observation{defaultValue, []string{spaced}, []string{spaced}}, true, false},
		"the right target":             {observation{value, []string{target}, nil}, false, false},
		"another target, but it works": {observation{value, []string{spaced}, []string{spaced}}, false, true},
		"the removal finds it":         {observation{defaultValue, []string{spaced}, nil}, false, true},
		"not stored":                   {observation{defaultValue, nil, nil}, false, true},
		"not removed":                  {observation{value, []string{target}, []string{target}}, false, true},
		"another value":                {observation{"5/5", []string{target}, nil}, false, true},
	} {
		symptoms, err := judge(c.o)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
