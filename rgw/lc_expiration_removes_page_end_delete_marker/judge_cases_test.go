package lc_expiration_removes_page_end_delete_marker_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		middle, end           state
		reproduced, wantError bool
	}{
		"both markers are there":     {kept, kept, false, false},
		"the one at the end is gone": {kept, back, true, false},
		"both are gone":              {back, back, false, true},
		"only the one in the middle": {back, kept, false, true},
		"the version is gone too":    {kept, state{Status: 404}, false, true},
		"it can be read regardless":  {kept, state{Marker: true, Status: 200}, false, true},
	} {
		symptoms, err := judge(c.middle, c.end)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
