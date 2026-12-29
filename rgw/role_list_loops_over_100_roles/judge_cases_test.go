package role_list_loops_over_100_roles_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		listing               listing
		reproduced, wantError bool
	}{
		"the last page repeats":   {listing{Printed: 1000, Distinct: 150}, true, false},
		"the first page repeats":  {listing{Printed: 1000, Distinct: 100}, true, false},
		"each role once":          {listing{Ended: true, Printed: 150, Distinct: 150}, false, false},
		"only one page":           {listing{Ended: true, Printed: 100, Distinct: 100}, false, true},
		"repeated roles, but end": {listing{Ended: true, Printed: 250, Distinct: 150}, false, true},
		"complete, but failed":    {listing{Ended: true, Code: 1, Printed: 150, Distinct: 150}, false, true},
		"it hung":                 {listing{Printed: 150, Distinct: 150}, false, true},
	} {
		symptoms, err := judge(c.listing)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
