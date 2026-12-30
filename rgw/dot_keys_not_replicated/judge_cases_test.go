package dot_keys_not_replicated_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		here, there      objects
		symptom, failure bool
	}{
		"both are missing":         {all, ordinary, true, false},
		"all arrive":               {all, all, false, false},
		"the first zone lacks one": {objects{404, 200, 200}, ordinary, false, true},
		"nothing arrives":          {all, objects{404, 404, 404}, false, true},
		"one is missing":           {all, objects{200, 404, 200}, false, true},
		"the gateway has errors":   {all, objects{500, 500, 200}, false, true},
	} {
		symptoms, err := judge(c.here, c.there)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
