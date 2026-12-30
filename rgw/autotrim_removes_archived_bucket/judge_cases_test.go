package autotrim_removes_archived_bucket_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"an instance is gone":        {observation{Kept: 2, Left: 1}, true, false},
		"all are left":               {observation{Kept: 2, Left: 2}, false, false},
		"the command is refused":     {observation{Exit: 1, Kept: 2, Left: 2}, false, false},
		"it fails after the removal": {observation{Exit: 1, Kept: 2, Left: 1}, false, true},
		"there were none":            {observation{}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
