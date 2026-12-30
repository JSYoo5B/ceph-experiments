package python_group_snaps_missing_group_crashes_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"abort":              {observation{Exit: aborted}, true, false},
		"segmentation fault": {observation{Exit: segfault}, true, false},
		"exceptions":         {observation{Missing: rounds}, false, false},
		"an empty list":      {observation{Empty: rounds}, false, false},
		"another exception":  {observation{Exit: 1}, false, true},
		"some exceptions":    {observation{Missing: 1, Empty: rounds - 1}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
