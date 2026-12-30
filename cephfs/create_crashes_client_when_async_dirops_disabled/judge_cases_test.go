package create_crashes_client_when_async_dirops_disabled_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"abort":                  {observation{0, "ECONNABORTED", false, true}, true, false},
		"abort after some files": {observation{7, "ENOTCONN", false, true}, true, false},
		"all files":              {observation{files, "", true, false}, false, false},
		"error without abort":    {observation{0, "EIO", true, false}, false, true},
		"end without abort":      {observation{0, "ENOTCONN", false, false}, false, true},
		"abort after all files":  {observation{files, "", false, true}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
