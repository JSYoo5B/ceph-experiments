package copy_in_place_loses_tail_test

import "testing"

func TestJudge(t *testing.T) {
	complete, lost := object{200, 200, size, true}, object{200, 404, 200, false}
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"the answer ends early":     {observation{complete, complete, complete, object{200, 200, 4 << 20, false}}, true, false},
		"the read fails":            {observation{complete, complete, complete, lost}, true, false},
		"the object is complete":    {observation{complete, complete, complete, complete}, false, false},
		"the object is gone":        {observation{complete, complete, complete, object{404, 404, 200, false}}, false, true},
		"the object has other data": {observation{complete, complete, complete, object{200, 200, size, false}}, false, true},
		"the source is lost":        {observation{lost, complete, complete, complete}, false, true},
		"the copy is lost":          {observation{complete, lost, complete, complete}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
