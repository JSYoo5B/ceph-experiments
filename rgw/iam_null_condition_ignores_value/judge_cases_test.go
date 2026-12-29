package iam_null_condition_ignores_value_test

import "testing"

func TestJudge(t *testing.T) {
	whenAbsent, whenPresent := answers{allowed, denied}, answers{denied, allowed}
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"the value is ignored":     {observation{whenAbsent, whenAbsent}, true, false},
		"the value counts":         {observation{whenAbsent, whenPresent}, false, false},
		"true has another effect":  {observation{whenPresent, whenPresent}, false, true},
		"nothing is denied":        {observation{whenAbsent, answers{allowed, allowed}}, false, true},
		"everything is denied":     {observation{whenAbsent, answers{denied, denied}}, false, true},
		"the gateway has an error": {observation{whenAbsent, answers{answer{500, "InternalError"}, allowed}}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
