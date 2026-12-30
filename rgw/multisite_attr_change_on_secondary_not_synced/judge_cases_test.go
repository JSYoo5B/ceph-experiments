package multisite_attr_change_on_secondary_not_synced_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"the first zone has the old ones": {observation{initial, changed}, true, false},
		"both have the new ones":          {observation{changed, changed}, false, false},
		"only the tag arrived":            {observation{attributes{"new", true}, changed}, false, true},
		"the object is gone":              {observation{attributes{}, changed}, false, true},
		"the change was undone":           {observation{initial, initial}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
