package full_sync_percent_key_stuck_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		control, got     int
		symptom, failure bool
	}{
		"one page":           {objects, page, true, false},
		"all":                {objects, objects, false, false},
		"no working control": {page, page, false, true},
		"nothing":            {objects, 0, false, true},
		"half a page":        {objects, 500, false, true},
	} {
		symptoms, err := judge(c.control, c.got)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
