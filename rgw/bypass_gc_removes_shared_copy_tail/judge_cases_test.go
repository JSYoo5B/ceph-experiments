package bypass_gc_removes_shared_copy_tail_test

import "testing"

func TestJudge(t *testing.T) {
	complete, short := source{200, 200, size, true}, source{200, 200, 4 << 20, true}
	busy, gone := source{200, 503, 200, false}, source{404, 404, 200, false}
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"the data is lost":              {observation{complete, complete, short, complete, 2, 0}, true, false},
		"the source is complete":        {observation{complete, complete, complete, complete, 2, 2}, false, false},
		"the read stops, data is there": {observation{complete, complete, short, complete, 2, 2}, false, true},
		"the gateway stalls":            {observation{complete, complete, short, short, 2, 0}, false, true},
		"the gateway is busy":           {observation{complete, complete, busy, complete, 2, 0}, false, true},
		"other data arrives":            {observation{complete, complete, source{200, 200, 4 << 20, false}, complete, 2, 0}, false, true},
		"complete, but data is lost":    {observation{complete, complete, complete, complete, 2, 0}, false, true},
		"the source is gone":            {observation{complete, complete, gone, complete, 2, 0}, false, true},
		"the source has other data":     {observation{complete, complete, source{200, 200, size, false}, complete, 2, 2}, false, true},
		"the copy shares nothing":       {observation{complete, complete, complete, complete, 0, 0}, false, true},
		"the control lost its data":     {observation{short, complete, complete, complete, 2, 2}, false, true},
		"the source was never stored":   {observation{complete, gone, complete, complete, 2, 2}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
