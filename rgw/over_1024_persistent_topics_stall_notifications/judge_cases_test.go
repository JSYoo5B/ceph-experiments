package over_1024_persistent_topics_stall_notifications_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		got                   delivery
		reproduced, wantError bool
	}{
		"both arrived":              {delivery{Persistent: true, Direct: true}, false, false},
		"the persistent is missing": {delivery{Direct: true}, true, false},
		"the other is missing":      {delivery{Persistent: true}, false, true},
		"none arrived":              {delivery{}, false, true},
	} {
		symptoms, err := judge(c.got)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
