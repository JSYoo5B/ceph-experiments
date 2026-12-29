package unknown_retention_period_prunes_all_test

import "testing"

func TestJudge(t *testing.T) {
	all := snapshots{old, true}
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"all are deleted":             {observation{0, all, snapshots{0, true}}, true, false},
		"the period is refused":       {observation{2, all, all}, false, false},
		"the period has no effect":    {observation{0, all, all}, false, true},
		"some are deleted":            {observation{0, all, snapshots{2, true}}, false, true},
		"refused, but deleted":        {observation{2, all, snapshots{0, true}}, false, true},
		"the manual one is deleted":   {observation{0, all, snapshots{}}, false, true},
		"the control loses snapshots": {observation{0, snapshots{0, true}, snapshots{0, true}}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
