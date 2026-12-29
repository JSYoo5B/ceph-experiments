package acl_change_not_replicated_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		here, there, owner int
		symptom, failure   bool
	}{
		"still public":              {403, 200, 200, true, false},
		"private in both zones":     {403, 403, 200, false, false},
		"public in the first zone":  {200, 200, 200, false, true},
		"the object is gone":        {403, 404, 404, false, true},
		"the owner is refused":      {403, 403, 403, false, true},
		"the second zone is silent": {403, 0, 200, false, true},
	} {
		symptoms, err := judge(c.here, c.there, c.owner)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
