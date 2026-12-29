package iam_arn_condition_never_matches_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		reply                 reply
		key                   string
		reproduced, wantError bool
	}{
		"it was stored":           {reply{Status: 200}, keyTwo, true, false},
		"it was denied":           {denied, "", false, false},
		"denied, but it is there": {denied, keyTwo, false, true},
		"it has the other key":    {reply{Status: 200}, keyOne, false, true},
		"it has no key":           {reply{Status: 200}, "", false, true},
		"another error":           {reply{Status: 400, Code: "InvalidArgument"}, "", false, true},
	} {
		symptoms, err := judge(c.reply, c.key)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
