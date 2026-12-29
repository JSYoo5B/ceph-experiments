package rank0_damaged_after_interrupted_stop_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		mdsMap
		symptom, failure bool
	}{
		"rank 0 is damaged": {mdsMap{In: []int{0}, Damaged: []int{0}}, true, false},
		"no rank is left":   {mdsMap{}, false, false},
		"rank 0 runs":       {mdsMap{In: []int{0}}, false, true},
		"rank 0 has failed": {mdsMap{In: []int{0}, Failed: []int{0}}, false, true},
	} {
		symptoms, err := judge(c.mdsMap)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
