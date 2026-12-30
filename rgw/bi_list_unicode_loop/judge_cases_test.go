package bi_list_unicode_loop_test

import "testing"

func TestJudge(t *testing.T) {
	good := result{Listing: listing{Entries: 4 * objects, Distinct: 4 * objects, Ended: true}}
	loop := listing{Entries: limit, Distinct: 1000}
	for name, c := range map[string]struct {
		control, got          result
		reproduced, wantError bool
	}{
		"both are complete":           {good, good, false, false},
		"it repeats":                  {good, result{loop, timedOut}, true, false},
		"it repeats, but reshards":    {good, result{loop, 0}, false, true},
		"it lists, but no resharding": {good, result{good.Listing, timedOut}, false, true},
		"the listing failed":          {good, result{listing{}, 1}, false, true},
		"entries are missing":         {good, result{listing{Entries: 10, Distinct: 10, Ended: true}, 0}, false, true},
		"it was slow":                 {good, result{listing{Entries: 10, Distinct: 10}, timedOut}, false, true},
		"the control repeats":         {result{loop, timedOut}, result{loop, timedOut}, false, true},
		"the control has no objects":  {result{listing{Ended: true}, 0}, good, false, true},
	} {
		symptoms, err := judge(c.control, c.got)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
