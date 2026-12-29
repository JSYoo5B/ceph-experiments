package suspended_copy_keeps_olh_test

import "testing"

func TestJudge(t *testing.T) {
	good := reply{Status: 200, Body: data}
	for name, c := range map[string]struct {
		control, copied       reply
		running               bool
		reproduced, wantError bool
	}{
		"both can be read":       {good, good, true, false, false},
		"the copy is gone":       {good, reply{Status: 404, Body: "NoSuchKey"}, true, true, false},
		"the copy is empty":      {good, reply{Status: 200}, true, true, false},
		"the gateway crashed":    {good, reply{Lost: true}, false, true, false},
		"only the answer failed": {good, reply{Lost: true}, true, false, true},
		"a server error":         {good, reply{Status: 500}, true, false, true},
		"it has other bytes":     {good, reply{Status: 200, Body: "older bytes"}, true, false, true},
		"it ended later":         {good, good, false, false, true},
		"the control is gone":    {reply{Status: 404}, reply{Status: 404}, true, false, true},
	} {
		symptoms, err := judge(c.control, c.copied, c.running)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
