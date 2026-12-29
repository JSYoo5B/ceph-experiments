package role_delete_not_replicated_test

import "testing"

func TestJudge(t *testing.T) {
	ok, gone, failed := answer{Status: 200}, answer{404, "NoSuchEntity"}, answer{500, "InternalError"}
	here, away := result{ok, ok}, result{gone, gone}
	for name, c := range map[string]struct {
		before           result
		master           answer
		after            result
		symptom, failure bool
	}{
		"the role stays":                 {here, gone, here, true, false},
		"the role goes":                  {here, gone, away, false, false},
		"it was never there":             {away, gone, away, false, true},
		"the first zone still has it":    {here, ok, here, false, true},
		"it goes but can be assumed":     {here, gone, result{gone, ok}, false, true},
		"it stays but cannot be assumed": {here, gone, result{ok, gone}, false, true},
		"the gateway has an error":       {here, gone, result{gone, failed}, false, true},
	} {
		symptoms, err := judge(c.before, c.master, c.after)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
