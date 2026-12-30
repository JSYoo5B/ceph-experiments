package flock_upgrade_then_unlock_leaves_held_lock_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"a lock is left":  {observation{Control: true, Waited: true, Interrupted: true}, true, false},
		"no lock is left": {observation{Control: true, Waited: true, Interrupted: true, Exclusive: true}, false, false},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
