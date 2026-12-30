package user_modify_drops_user_policy_test

import "testing"

func TestJudge(t *testing.T) {
	ok, denied, missing := answer{200, ""}, answer{403, "AccessDenied"}, answer{404, "NoSuchEntity"}
	one := []string{policyName}
	for name, c := range map[string]struct {
		outcome               outcome
		reproduced, wantError bool
	}{
		"no such entity":          {outcome{missing, nil, ok}, true, false},
		"an empty list":           {outcome{ok, nil, ok}, true, false},
		"in force":                {outcome{ok, one, denied}, false, false},
		"listed, not enforced":    {outcome{ok, one, ok}, false, true},
		"gone, but still denied":  {outcome{missing, nil, denied}, false, true},
		"the list failed":         {outcome{answer{500, "InternalError"}, nil, ok}, false, true},
		"another policy":          {outcome{ok, []string{"other"}, denied}, false, true},
		"the creation has failed": {outcome{missing, nil, answer{500, "InternalError"}}, false, true},
	} {
		symptoms, err := judge(c.outcome)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
