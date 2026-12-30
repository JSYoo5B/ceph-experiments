package multisite_local_unlink_olh_epoch_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"the zones differ":          {observation{"3", "4"}, true, false},
		"the zones agree":           {observation{"4", "4"}, false, false},
		"the master zone is behind": {observation{"4", "3"}, false, true},
		"both zones are behind":     {observation{"3", "3"}, false, true},
		"the object is gone":        {observation{"", "4"}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
