package multipart_complete_overlap_gc_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"the data is gone":            {observation{200, 200, 404, false, false}, true, false},
		"the second is refused":       {observation{200, 500, 200, true, true}, false, false},
		"both succeed":                {observation{200, 200, 200, false, true}, false, true},
		"it fails for another reason": {observation{200, 500, 200, false, true}, false, true},
		"it is not allowed":           {observation{200, 403, 200, false, true}, false, true},
		"the gateway is busy":         {observation{200, 503, 200, false, true}, false, true},
		"the data is wrong":           {observation{200, 200, 200, false, false}, false, true},
		"the first fails":             {observation{500, 200, 200, false, true}, false, true},
		"the second has no answer":    {observation{200, 0, 200, false, true}, false, true},
		"refused, but gone":           {observation{200, 500, 404, true, false}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
