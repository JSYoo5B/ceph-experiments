package python_encryption_load2_rejects_text_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"refused":    {observation{Text: refused}, true, false},
		"opened":     {observation{Text: opened}, false, false},
		"wrong data": {observation{Text: "wrong data"}, false, true},
		"no result":  {observation{}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
