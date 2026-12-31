package snapshot_readdir_eviction

import (
	"slices"
	"testing"
)

func TestFileNames(t *testing.T) {
	if names := fileNames("live-", 3000); len(names) != 3000 || names[0] != "live-0000" || names[2999] != "live-2999" {
		t.Errorf("%d names from %s to %s", len(names), names[0], names[len(names)-1])
	}
}

func TestCompare(t *testing.T) {
	want, other := fileNames("snap-", 100), fileNames("live-", 100)
	reversed := slices.Clone(want)
	slices.Reverse(reversed)
	for name, c := range map[string]struct {
		got              []string
		want             comparison
		same, onlyWanted bool
	}{
		"the names":                 {want, comparison{}, true, true},
		"in another order":          {reversed, comparison{}, true, true},
		"some of them":              {want[:40], comparison{Missing: 60}, false, true},
		"then of the other state":   {slices.Concat(want[:40], other[30:]), comparison{Missing: 60, Other: 70}, false, false},
		"and one of the other":      {slices.Concat(want, other[7:8]), comparison{Other: 1}, false, false},
		"one of them twice":         {slices.Concat(want, want[1:2]), comparison{Twice: 1}, false, false},
		"and an unknown one":        {slices.Concat(want, []string{"stray"}), comparison{Unknown: 1}, false, false},
		"an unknown one, but twice": {slices.Concat(want[1:], []string{"stray", "stray"}), comparison{Missing: 1, Unknown: 1}, false, false},
		"nothing":                   {nil, comparison{Missing: 100}, false, true},
	} {
		got := compare(c.got, want, other)
		if got != c.want || got.same() != c.same || got.onlyWanted() != c.onlyWanted {
			t.Errorf("%s: %+v, same %t, only wanted names %t", name, got, got.same(), got.onlyWanted())
		}
	}
}
