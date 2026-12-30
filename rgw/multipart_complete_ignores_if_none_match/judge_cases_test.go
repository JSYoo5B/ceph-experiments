package multipart_complete_ignores_if_none_match_test

import "testing"

func TestJudge(t *testing.T) {
	stored, refused := result{200, "", newData}, result{412, "PreconditionFailed", oldData}
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"the object is replaced":           {observation{refused, stored, stored}, true, false},
		"the completion is refused":        {observation{refused, stored, refused}, false, false},
		"refused, but replaced":            {observation{refused, stored, result{412, "PreconditionFailed", newData}}, false, true},
		"accepted, but not replaced":       {observation{refused, stored, result{200, "", oldData}}, false, true},
		"a single request is not refused":  {observation{stored, stored, stored}, false, true},
		"a new key is refused":             {observation{refused, refused, refused}, false, true},
		"the completion has another error": {observation{refused, stored, result{500, "InternalError", oldData}}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
