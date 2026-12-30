package unknown_retention_period_prunes_all_test

import "testing"

func TestJudge(t *testing.T) {
	all := snapshots{old, true}
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"all are deleted":             {observation{accepted, all, snapshots{0, true}}, true, false},
		"the period is refused":       {observation{refused, all, all}, false, false},
		"the command fails":           {observation{failed, all, all}, false, true},
		"the period has no effect":    {observation{accepted, all, all}, false, true},
		"some are deleted":            {observation{accepted, all, snapshots{2, true}}, false, true},
		"refused, but deleted":        {observation{refused, all, snapshots{0, true}}, false, true},
		"the manual one is deleted":   {observation{accepted, all, snapshots{}}, false, true},
		"the control loses snapshots": {observation{accepted, snapshots{0, true}, snapshots{0, true}}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}

func TestAnswer(t *testing.T) {
	for output, want := range map[string]answer{
		"Error ENOENT: Retention spec 2T is invalid":   refused,
		"Error ENOENT: No schedule found for /unknown": failed,
		"Error EIO: database is locked":                failed,
	} {
		if got := newAnswer(2, output); got != want {
			t.Errorf("%s: got %s, want %s", output, got, want)
		}
	}
	if got := newAnswer(0, "Retention added to path /unknown"); got != accepted {
		t.Errorf("got %s, want %s", got, accepted)
	}
}
