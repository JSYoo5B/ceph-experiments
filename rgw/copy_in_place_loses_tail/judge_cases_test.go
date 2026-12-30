package copy_in_place_loses_tail_test

import "testing"

func TestJudge(t *testing.T) {
	complete, short := object{200, 200, size, true}, object{200, 200, 4 << 20, true}
	busy, gone := object{200, 503, 200, false}, object{404, 404, 200, false}
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"the data is lost":              {observation{complete, complete, complete, short, complete, 2, 0}, true, false},
		"the object is complete":        {observation{complete, complete, complete, complete, complete, 2, 2}, false, false},
		"the read stops, data is there": {observation{complete, complete, complete, short, complete, 2, 2}, false, true},
		"the gateway stalls":            {observation{complete, complete, complete, short, short, 2, 0}, false, true},
		"the gateway is busy":           {observation{complete, complete, complete, busy, complete, 2, 0}, false, true},
		"other data arrives":            {observation{complete, complete, complete, object{200, 200, 4 << 20, false}, complete, 2, 0}, false, true},
		"complete, but data is lost":    {observation{complete, complete, complete, complete, complete, 2, 0}, false, true},
		"the object is gone":            {observation{complete, complete, complete, gone, complete, 2, 0}, false, true},
		"the object has other data":     {observation{complete, complete, complete, object{200, 200, size, false}, complete, 2, 2}, false, true},
		"it has no RADOS objects":       {observation{complete, complete, complete, complete, complete, 0, 0}, false, true},
		"the source is lost":            {observation{short, complete, complete, complete, complete, 2, 2}, false, true},
		"the copy is lost":              {observation{complete, short, complete, complete, complete, 2, 2}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
