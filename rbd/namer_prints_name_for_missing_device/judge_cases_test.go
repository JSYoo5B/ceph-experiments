package namer_prints_name_for_missing_device_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"separators":              {observation{0, "/@"}, true, false},
		"an error":                {observation{1, ""}, false, false},
		"separators and an error": {observation{1, "/@"}, false, true},
		"nothing without error":   {observation{0, ""}, false, true},
		"no helper":               {observation{127, ""}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
