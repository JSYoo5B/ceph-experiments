package head_write_timeout_deletes_tails_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		late             object
		symptom, failure bool
	}{
		"the read fails":            {object{200, 404, 200, false}, true, false},
		"the answer ends early":     {object{200, 200, 4 << 20, false}, true, false},
		"the object is whole":       {whole, false, false},
		"the object is not visible": {object{404, 404, 200, false}, false, true},
		"it has other data":         {object{200, 200, size, false}, false, true},
	} {
		symptoms, err := judge(c.late)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
