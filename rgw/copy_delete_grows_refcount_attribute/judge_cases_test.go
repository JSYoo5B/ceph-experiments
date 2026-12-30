package copy_delete_grows_refcount_attribute_test

import "testing"

func TestJudge(t *testing.T) {
	for growth, c := range map[int]struct{ symptom, failure bool }{
		50 * copies:   {true, false},
		16 * copies:   {true, false},
		16*copies - 1: {false, true},
		64:            {false, true},
		-64:           {false, true},
		2:             {false, false},
		0:             {false, false},
	} {
		symptoms, err := judge(growth)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%d bytes: got %q, %v", growth, symptoms, err)
		}
	}
}
