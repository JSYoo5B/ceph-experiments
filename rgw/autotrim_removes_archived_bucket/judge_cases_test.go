package autotrim_removes_archived_bucket_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"an instance is gone":          {observation{true, 1, 2, 1, 0, ""}, true, false},
		"all are left":                 {observation{true, 1, 2, 2, 0, ""}, false, false},
		"none can be removed":          {observation{false, 0, 1, 1, 0, ""}, false, false},
		"the command is refused":       {observation{true, 1, 2, 2, 1, refusal + " (e.g. an archive zone)."}, false, false},
		"it fails for another reason":  {observation{true, 1, 2, 2, 1, "trim manager init failed"}, false, true},
		"it crashes":                   {observation{true, 1, 2, 2, 139, ""}, false, true},
		"it fails after the removal":   {observation{true, 1, 2, 1, 1, ""}, false, true},
		"there were none":              {observation{}, false, true},
		"the mark has not arrived":     {observation{true, 0, 1, 1, 0, ""}, false, true},
		"refused, but nothing to trim": {observation{true, 0, 1, 1, 1, refusal}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
