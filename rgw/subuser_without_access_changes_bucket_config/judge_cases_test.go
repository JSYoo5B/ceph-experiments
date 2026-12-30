package subuser_without_access_changes_bucket_config_test

import "testing"

func TestJudge(t *testing.T) {
	before, wanted := settings{"Enabled", "a", 1}, settings{"Suspended", "b", 2}
	ok := reply{Status: 200}
	made := attempt{"s", []reply{ok, ok, ok}, before, wanted, wanted}
	refused := attempt{"s", []reply{denied, denied, denied}, before, wanted, before}
	mixed := attempt{"s", []reply{ok, denied, denied}, before, wanted, settings{"Suspended", "a", 1}}
	noEffect := attempt{"s", []reply{ok, ok, ok}, before, wanted, before}
	badKey := attempt{"s", []reply{{403, "InvalidAccessKeyId"}, denied, denied}, before, wanted, before}
	for name, c := range map[string]struct {
		attempts              []attempt
		reproduced, wantError bool
	}{
		"both changed all":        {[]attempt{made, made}, true, false},
		"both were denied":        {[]attempt{refused, refused}, false, false},
		"only one changed them":   {[]attempt{made, refused}, false, true},
		"one setting was changed": {[]attempt{mixed, mixed}, false, true},
		"accepted, but no effect": {[]attempt{noEffect, noEffect}, false, true},
		"another refusal":         {[]attempt{badKey, refused}, false, true},
		"no attempt":              {nil, false, true},
	} {
		symptoms, err := judge(c.attempts)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
