package snap_schedule_ignores_mds_snap_limit

import "testing"

func TestKeptBy(t *testing.T) {
	for name, c := range map[string]struct {
		snapshots
		retention int
		want      bool
	}{
		"the surplus is deleted":        {snapshots{8, 2}, 10, true},
		"the last pass has not ended":   {snapshots{9, 2}, 10, true},
		"nothing is deleted":            {snapshots{old, 2}, 10, false},
		"too much is deleted":           {snapshots{0, 2}, 10, false},
		"there is no surplus":           {snapshots{old, 2}, 150, true},
		"old ones are deleted":          {snapshots{120, 2}, 150, false},
		"the default limit":             {snapshots{97, 2}, 99, true},
		"the default limit, not ended":  {snapshots{98, 2}, 99, true},
		"another number":                {snapshots{120, 2}, 99, false},
		"all are left over the default": {snapshots{old, 2}, 99, false},
	} {
		if got := c.snapshots.keptBy(c.retention); got != c.want {
			t.Errorf("%s: %t", name, got)
		}
	}
}
