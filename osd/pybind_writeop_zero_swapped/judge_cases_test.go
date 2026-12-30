package pybind_writeop_zero_swapped_test

import "testing"

func TestJudge(t *testing.T) {
	control := object{After: []zeros{{8192, 8192}}}
	for name, c := range map[string]struct {
		objects          []object
		symptom, failure bool
	}{
		"the numbers are swapped":   {[]object{{After: []zeros{{4096, 32768}}}, control}, true, false},
		"the range is right":        {[]object{{After: []zeros{{32768, 4096}}}, control}, false, false},
		"nothing is zeroed":         {[]object{{}, control}, false, true},
		"two ranges are zeroed":     {[]object{{After: []zeros{{4096, 4096}, {32768, 4096}}}, control}, false, true},
		"the control has no zeros":  {[]object{{After: []zeros{{4096, 32768}}}, {}}, false, true},
		"the object had zeros":      {[]object{{Before: []zeros{{0, 1}}, After: []zeros{{4096, 32768}}}, control}, false, true},
		"the program has no result": {nil, false, true},
	} {
		symptoms, err := judge(c.objects)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
