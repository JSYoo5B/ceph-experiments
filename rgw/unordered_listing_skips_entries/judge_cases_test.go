package unordered_listing_skips_entries_test

import (
	"slices"
	"testing"
)

func TestJudge(t *testing.T) {
	all := keys()
	reversed := slices.Clone(all)
	slices.Reverse(reversed)
	for name, c := range map[string]struct {
		listed                []string
		reproduced, wantError bool
	}{
		"all in order":       {all, false, false},
		"all in another":     {reversed, false, false},
		"one is missing":     {all[1:], true, false},
		"two are missing":    {all[2:], false, true},
		"it is cut off":      {all[:400], false, true},
		"nothing is listed":  {nil, false, true},
		"one is there twice": {append(slices.Clone(all), all[0]), false, true},
		"an unknown key":     {append(slices.Clone(all[1:]), "upload-0001"), false, true},
	} {
		symptoms, err := judge(c.listed)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
