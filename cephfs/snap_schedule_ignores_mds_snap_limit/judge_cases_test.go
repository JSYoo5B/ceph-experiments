package snap_schedule_ignores_mds_snap_limit_test

import "testing"

func TestJudge(t *testing.T) {
	kept := snapshots{old, 2}
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"old snapshots are deleted":     {observation{kept, snapshots{97, 2}}, true, false},
		"the last pass has not ended":   {observation{kept, snapshots{98, 2}}, true, false},
		"all are kept":                  {observation{kept, kept}, false, false},
		"a few are deleted":             {observation{kept, snapshots{120, 2}}, false, true},
		"the schedule did not run":      {observation{kept, snapshots{old, 0}}, false, true},
		"the control deletes snapshots": {observation{snapshots{97, 2}, snapshots{97, 2}}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
