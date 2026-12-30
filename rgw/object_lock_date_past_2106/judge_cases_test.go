package object_lock_date_past_2106_test

import (
	"testing"
	"time"
)

func TestJudge(t *testing.T) {
	now := time.Date(2026, time.December, 30, 0, 0, 0, 0, time.UTC)
	wrapped := time.Unix(farDate.Unix()%(1<<32), 0)
	for name, c := range map[string]struct {
		outcome               outcome
		reproduced, wantError bool
	}{
		"wrapped and deleted":         {outcome{wrapped, 204, "", false}, true, false},
		"kept":                        {outcome{farDate, 403, "AccessDenied", true}, false, false},
		"wrapped, but refused":        {outcome{wrapped, 403, "AccessDenied", true}, false, true},
		"wrapped, but still there":    {outcome{wrapped, 204, "", true}, false, true},
		"the right date, but deleted": {outcome{farDate, 204, "", false}, false, true},
		"another date in the future":  {outcome{now.AddDate(1, 0, 0), 403, "AccessDenied", true}, false, true},
		"refused for another reason":  {outcome{farDate, 400, "InvalidRequest", true}, false, true},
	} {
		symptoms, err := judge(c.outcome, now)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
