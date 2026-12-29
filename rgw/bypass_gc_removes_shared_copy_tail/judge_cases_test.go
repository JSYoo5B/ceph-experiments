package bypass_gc_removes_shared_copy_tail_test

import "testing"

func TestJudge(t *testing.T) {
	complete := source{200, 200, size, true}
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"the answer ends early":       {observation{complete, complete, source{200, 200, 4 << 20, false}}, true, false},
		"the read fails":              {observation{complete, complete, source{200, 404, 200, false}}, true, false},
		"the source is complete":      {observation{complete, complete, complete}, false, false},
		"the source is gone":          {observation{complete, complete, source{404, 404, 200, false}}, false, true},
		"the source has other data":   {observation{complete, complete, source{200, 200, size, false}}, false, true},
		"the control lost its data":   {observation{source{200, 404, 200, false}, complete, complete}, false, true},
		"the source was never stored": {observation{complete, source{404, 404, 200, false}, complete}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
