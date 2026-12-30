package object_lock_days_overflow_test

import (
	"testing"
	"time"
)

func TestJudge(t *testing.T) {
	stored := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	far := stored.Add(farDays * 24 * time.Hour)
	for name, c := range map[string]struct {
		outcome               outcome
		reproduced, wantError bool
	}{
		"a date in the past":         {outcome{stored, stored.AddDate(-27, 0, 0), 204, "", false}, true, false},
		"the time of the upload":     {outcome{stored, stored.Add(time.Second), 204, "", false}, true, false},
		"kept":                       {outcome{stored, far.Add(time.Second), 403, "AccessDenied", true}, false, false},
		"kept with a date in past":   {outcome{stored, stored, 403, "AccessDenied", true}, false, true},
		"deleted with a right date":  {outcome{stored, far, 204, "", false}, false, true},
		"locked for a shorter time":  {outcome{stored, stored.AddDate(1, 0, 0), 403, "AccessDenied", true}, false, true},
		"answered 204, but is there": {outcome{stored, stored, 204, "", true}, false, true},
	} {
		symptoms, err := judge(c.outcome)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
