package copy_from_leaves_stale_omap_on_recovered_replica_test

import "testing"

func TestJudge(t *testing.T) {
	found := func(name string, errors ...string) inconsistency {
		i := inconsistency{Errors: errors}
		i.Object.Name = name
		return i
	}
	keys := func(n int) map[string]int { return map[string]int{target: n, targetOmap: 1, targetUp: 0} }
	for name, c := range map[string]struct {
		o                     observation
		reproduced, wantError bool
	}{
		"all are equal":           {observation{nil, keys(0)}, false, false},
		"the target differs":      {observation{[]inconsistency{found(target, mismatch)}, keys(0)}, true, false},
		"old keys are listed":     {observation{[]inconsistency{found(target, mismatch)}, keys(50)}, false, true},
		"old keys, not found":     {observation{nil, keys(50)}, false, true},
		"some old keys":           {observation{[]inconsistency{found(target, mismatch)}, keys(7)}, false, true},
		"a control differs":       {observation{[]inconsistency{found(targetUp, mismatch)}, keys(0)}, false, true},
		"two differ":              {observation{[]inconsistency{found(target, mismatch), found(targetOmap, mismatch)}, keys(0)}, false, true},
		"the data differs":        {observation{[]inconsistency{found(target, "data_digest_mismatch")}, keys(0)}, false, true},
		"a control lost its omap": {observation{nil, map[string]int{}}, false, true},
	} {
		symptoms, err := judge(c.o)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
