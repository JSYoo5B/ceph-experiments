package append_other_storage_class_unreadable_test

import "testing"

func TestJudge(t *testing.T) {
	first, second := parts()
	good := reply{Status: 200, Body: first + second}
	for name, c := range map[string]struct {
		control, mixed        reply
		reproduced, wantError bool
	}{
		"both can be read":           {good, good, false, false},
		"it cannot be found":         {good, reply{Status: 404, Body: "NoSuchKey"}, true, false},
		"it ends after the first":    {good, reply{Status: 200, Body: first, Lost: true}, true, false},
		"it has no data":             {good, reply{Status: 200, Lost: true}, true, false},
		"it has other data":          {good, reply{Status: 200, Body: second}, false, true},
		"no answer":                  {good, reply{Lost: true}, false, true},
		"a server error":             {good, reply{Status: 500}, false, true},
		"the control cannot be read": {reply{Status: 404}, reply{Status: 404}, false, true},
	} {
		symptoms, err := judge(c.control, c.mixed)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
