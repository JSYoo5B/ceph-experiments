package datalog_add_entry_deadlock

import "testing"

func TestStatuses(t *testing.T) {
	for name, c := range map[string]struct {
		statuses statuses
		want     bool
	}{
		"all have it":     {statuses{200, 200}, true},
		"one has another": {statuses{200, silent}, false},
		"no status":       {nil, false},
	} {
		if got := c.statuses.all(200); got != c.want {
			t.Errorf("%s: %t", name, got)
		}
	}
}
