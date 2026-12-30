package copy_delete_grows_refcount_attribute_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"a tag for each copy":      {observation{80, 80 + 50*copies}, true, false},
		"the least growth":         {observation{80, 80 + 16*copies}, true, false},
		"less than that":           {observation{80, 79 + 16*copies}, false, true},
		"too much for a fixed one": {observation{80, 144}, false, true},
		"it shrinks":               {observation{80, 16}, false, true},
		"a few bytes":              {observation{80, 82}, false, false},
		"the same size":            {observation{80, 80}, false, false},
		"no copy shares the tail":  {observation{-1, -1}, false, true},
		"gone after the trigger":   {observation{40, -1}, false, true},
		"absent after one copy":    {observation{-1, 50 * copies}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
