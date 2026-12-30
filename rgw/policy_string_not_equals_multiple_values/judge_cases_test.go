package policy_string_not_equals_multiple_values_test

import "testing"

func TestJudge(t *testing.T) {
	correct, open := answers{denied, allowed}, answers{allowed, allowed}
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"a listed value is allowed": {observation{correct, open}, true, false},
		"a listed value is denied":  {observation{correct, correct}, false, false},
		"one value is allowed":      {observation{open, open}, false, true},
		"everything is denied":      {observation{correct, answers{denied, denied}}, false, true},
		"the gateway has an error":  {observation{correct, answers{answer{500, "InternalError"}, allowed}}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
