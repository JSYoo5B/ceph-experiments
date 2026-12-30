package iam_arn_condition_never_matches_test

import "testing"

func TestJudge(t *testing.T) {
	none := object{Status: 404}
	for name, c := range map[string]struct {
		reply                 reply
		object                object
		reproduced, wantError bool
	}{
		"it was stored":           {reply{Status: 200}, object{200, keyTwo}, true, false},
		"it was denied":           {denied, none, false, false},
		"denied, but it is there": {denied, object{200, keyTwo}, false, true},
		"denied, the HEAD failed": {denied, object{Status: 500}, false, true},
		"denied, there is no key": {denied, object{Status: 200}, false, true},
		"stored, but not there":   {reply{Status: 200}, none, false, true},
		"it has the other key":    {reply{Status: 200}, object{200, keyOne}, false, true},
		"it has no key":           {reply{Status: 200}, object{Status: 200}, false, true},
		"another error":           {reply{Status: 400, Code: "InvalidArgument"}, none, false, true},
	} {
		symptoms, err := judge(c.reply, c.object)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
