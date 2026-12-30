package python_group_images_missing_group_is_empty_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"an empty list":  {empty, true, false},
		"an error":       {observation{"missing", 0}, false, false},
		"rbd fails too":  {observation{"missing", 2}, false, true},
		"only rbd fails": {observation{"0 images", 2}, false, true},
		"an image":       {observation{"1 images", 0}, false, true},
		"no answer":      {observation{"", 0}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
