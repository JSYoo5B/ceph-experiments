package sts_web_identity_alg_none_accepted_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		answer
		symptom, failure bool
	}{
		"credentials that work":        {accepted, true, false},
		"the token is refused":         {refused, false, false},
		"credentials that do not work": {answer{200, 403}, false, true},
		"another error":                {answer{Status: 500}, false, true},
	} {
		symptoms, err := judge(c.answer)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
