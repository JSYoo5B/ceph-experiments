package secondary_zone_user_keys_invalid_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		control, got     result
		symptom, failure bool
	}{
		"other keys":             {valid, result{false, 403, 403}, true, false},
		"the stored keys":        {valid, valid, false, false},
		"no working control":     {result{true, 403, 403}, result{false, 403, 403}, false, true},
		"other keys that work":   {valid, result{false, 200, 200}, false, true},
		"stored keys refused":    {valid, result{true, 403, 403}, false, true},
		"accepted in one zone":   {valid, result{false, 403, 200}, false, true},
		"the gateway has errors": {valid, result{false, 500, 500}, false, true},
	} {
		symptoms, err := judge(c.control, c.got)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
