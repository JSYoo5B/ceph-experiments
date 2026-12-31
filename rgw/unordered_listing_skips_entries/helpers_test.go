package unordered_listing_skips_entries

import (
	"slices"
	"testing"
)

func TestCompare(t *testing.T) {
	stored := []string{"a", "b", "c"}
	for name, c := range map[string]struct{ listed, missing, extra []string }{
		"all in order":       {listed: []string{"a", "b", "c"}},
		"all in another":     {listed: []string{"c", "a", "b"}},
		"one is missing":     {listed: []string{"a", "c"}, missing: []string{"b"}},
		"nothing is listed":  {missing: stored},
		"one is there twice": {listed: []string{"a", "b", "c", "a"}, extra: []string{"a"}},
		"an unknown key":     {listed: []string{"b", "c", "upload"}, missing: []string{"a"}, extra: []string{"upload"}},
	} {
		if missing, extra := compare(c.listed, stored); !slices.Equal(missing, c.missing) || !slices.Equal(extra, c.extra) {
			t.Errorf("%s: missing %q, extra %q", name, missing, extra)
		}
	}
}
