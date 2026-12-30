package dot_subvolume_name_marks_parent_directory_test

import "testing"

func TestJudge(t *testing.T) {
	marked, refused := observation{0, true, 22}, observation{22, false, 0}
	for name, c := range map[string]struct {
		first, second         observation
		reproduced, wantError bool
	}{
		"marked":                    {marked, observation{2, true, 22}, true, false},
		"refused":                   {refused, refused, false, false},
		"only one is marked":        {marked, refused, false, true},
		"marked, but it can create": {marked, observation{0, true, 0}, false, true},
		"not marked, cannot create": {refused, observation{22, false, 22}, false, true},
		"accepted, but not marked":  {refused, observation{0, false, 0}, false, true},
	} {
		symptoms, err := judge(map[string]observation{".": c.first, "..": c.second})
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
	if _, err := judge(nil); err == nil {
		t.Error("no names: no error")
	}
}
