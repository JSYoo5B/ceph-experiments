package group_snap_list_over_64

import (
	"slices"
	"testing"
)

func TestList(t *testing.T) {
	all := []string{snapshot(0), snapshot(1), snapshot(2)}
	for name, c := range map[string]struct {
		list     []string
		names    int
		complete bool
	}{
		"every snapshot":       {all, 3, true},
		"another order":        {[]string{all[2], all[0], all[1]}, 3, true},
		"repeated":             {slices.Repeat(all, 16), 3, false},
		"one is missing":       {all[:2], 2, false},
		"one replaces another": {[]string{all[0], all[1], all[0]}, 2, false},
		"an unknown one":       {[]string{all[0], all[1], "other"}, 3, false},
		"empty":                {nil, 0, false},
	} {
		if names(c.list) != c.names || complete(c.list, 3) != c.complete {
			t.Errorf("%s: %d names, complete %t", name, names(c.list), complete(c.list, 3))
		}
	}
}
