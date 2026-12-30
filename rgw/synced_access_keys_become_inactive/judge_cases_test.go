package synced_access_keys_become_inactive_test

import "testing"

func TestJudge(t *testing.T) {
	yes, no := true, false
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"the key is inactive":       {observation{&no, 403}, true, false},
		"the key is active":         {observation{&yes, 200}, false, false},
		"there is no flag":          {observation{nil, 200}, false, false},
		"an active key is refused":  {observation{&yes, 403}, false, true},
		"an inactive key is usable": {observation{&no, 200}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
