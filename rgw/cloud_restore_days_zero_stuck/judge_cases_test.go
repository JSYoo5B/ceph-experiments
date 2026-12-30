package cloud_restore_days_zero_stuck_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"the object stays marked":   {observation{202, 409, false, true}, true, false},
		"zero days are refused":     {observation{400, 202, true, false}, false, false},
		"the restore is only slow":  {observation{202, 409, true, false}, false, true},
		"no restore works":          {observation{400, 202, false, true}, false, true},
		"zero days have no effect":  {observation{202, 202, true, false}, false, true},
		"the gateway does not work": {observation{500, 500, false, false}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
