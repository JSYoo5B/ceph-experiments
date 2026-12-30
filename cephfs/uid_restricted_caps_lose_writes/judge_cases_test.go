package uid_restricted_caps_lose_writes_test

import "testing"

func TestJudge(t *testing.T) {
	complete := file{size, true}
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"the file is empty":            {observation{complete, file{}}, true, false},
		"the file has its data":        {observation{complete, complete}, false, false},
		"the file is too short":        {observation{complete, file{4096, false}}, false, true},
		"the file has other data":      {observation{complete, file{size, false}}, false, true},
		"the other file is also empty": {observation{file{}, file{}}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
