package client_evict_without_filter_evicts_all_test

import "testing"

func TestJudge(t *testing.T) {
	all := []client{serving, serving, serving}
	left := []client{serving, serving, evicted}
	none := []client{evicted, evicted, evicted}
	byID := eviction{Clients: left}
	const noFilter = "Invalid command: saw 0 of filters(<string>)..., expected at least 1"
	for name, c := range map[string]struct {
		report                report
		reproduced, wantError bool
	}{
		"every client was evicted":    {report{all, byID, eviction{Clients: none}}, true, false},
		"the command was refused":     {report{all, byID, eviction{Exit: 22, Output: noFilter, Clients: left}}, false, false},
		"it had no effect":            {report{all, byID, eviction{Clients: left}}, false, true},
		"it did not end":              {report{all, byID, eviction{Exit: 124, Clients: left}}, false, true},
		"another invalid command":     {report{all, byID, eviction{Exit: 22, Output: "Error EINVAL", Clients: left}}, false, true},
		"it failed otherwise":         {report{all, byID, eviction{Exit: 1, Clients: left}}, false, true},
		"it failed, but evicted":      {report{all, byID, eviction{Exit: 22, Output: noFilter, Clients: none}}, false, true},
		"it evicted only one":         {report{all, byID, eviction{Clients: []client{evicted, serving, evicted}}}, false, true},
		"evicted, but not blocked":    {report{all, byID, eviction{Clients: []client{{}, {}, evicted}}}, false, true},
		"the ID evicted every client": {report{all, eviction{Clients: none}, eviction{Clients: none}}, false, true},
		"the ID was refused":          {report{all, eviction{Exit: 22, Clients: left}, eviction{Exit: 22, Clients: left}}, false, true},
		"a client never worked":       {report{left, byID, eviction{Clients: none}}, false, true},
	} {
		symptoms, err := judge(c.report)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
