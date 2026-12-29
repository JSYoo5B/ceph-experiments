package unknown_retention_period_prunes_all_test

import "fmt"

// old is the number of old scheduled snapshots of each directory.
const old = 5

// snapshots counts the old scheduled snapshots that are left, and reports whether the one
// without a schedule is.
type snapshots struct {
	Old    int
	Manual bool
}

// observation has the snapshots of both directories and the exit status of the command
// with the unknown period.
type observation struct {
	Exit             int
	Control, Unknown snapshots
}

// judge returns the symptom that the unknown period deletes all scheduled snapshots.
func judge(o observation) ([]string, error) {
	all := snapshots{old, true}
	switch {
	case o.Control != all:
		return nil, fmt.Errorf("control not established: the snapshots with a known period: %+v", o.Control)
	case o.Exit == 0 && o.Unknown == snapshots{0, true}:
		return []string{"a retention with an unknown period deletes all scheduled snapshots"}, nil
	case o.Exit == 0 || o.Unknown != all:
		return nil, fmt.Errorf("the unknown period: exit status %d, %+v", o.Exit, o.Unknown)
	}
	return nil, nil
}
