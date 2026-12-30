package abort_during_complete_removes_tail_data_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"the data is gone":         {observation{200, 204, 404, false}, true, false},
		"the abort is refused":     {observation{200, 409, 200, true}, false, false},
		"the abort is not allowed": {observation{200, 403, 200, true}, false, true},
		"the upload is not found":  {observation{200, 404, 200, true}, false, true},
		"the abort fails":          {observation{200, 500, 200, true}, false, true},
		"the gateway is busy":      {observation{200, 503, 200, true}, false, true},
		"the abort does nothing":   {observation{200, 204, 200, true}, false, true},
		"the completion fails":     {observation{404, 204, 404, false}, false, true},
		"the data is wrong":        {observation{200, 409, 200, false}, false, true},
		"the abort has no answer":  {observation{200, 0, 200, true}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
