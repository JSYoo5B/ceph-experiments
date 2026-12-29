package multipart_object_lock_headers_dropped_test

import "testing"

func TestJudge(t *testing.T) {
	const none = "ObjectLockConfigurationNotFoundError"
	for name, c := range map[string]struct {
		outcome               outcome
		reproduced, wantError bool
	}{
		"dropped and deleted":         {outcome{"", none, 204, "", false}, true, false},
		"held":                        {outcome{"ON", "", 403, "AccessDenied", true}, false, false},
		"no hold, but refused":        {outcome{"", none, 403, "AccessDenied", true}, false, true},
		"no hold, but still there":    {outcome{"", none, 204, "", true}, false, true},
		"held, but deleted":           {outcome{"ON", "", 204, "", false}, false, true},
		"the hold is off":             {outcome{"OFF", "", 204, "", false}, false, true},
		"no object to have a hold":    {outcome{"", "NoSuchKey", 204, "", false}, false, true},
		"refused for another reason":  {outcome{"ON", "", 400, "InvalidRequest", true}, false, true},
		"refused, but no longer here": {outcome{"ON", "", 403, "AccessDenied", false}, false, true},
	} {
		symptoms, err := judge(c.outcome)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
