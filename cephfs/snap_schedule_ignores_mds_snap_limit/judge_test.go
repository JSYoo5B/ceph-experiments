package snap_schedule_ignores_mds_snap_limit_test

import "fmt"

// old is the number of old snapshots of each directory.
const old = 130

// few is a retention that is smaller than old and than any limit.
const few = 10

// snapshots counts the old snapshots that are left and those that the schedule added.
type snapshots struct {
	Old, New int
}

// observation has the snapshots with a retention of few, and those with the large retention
// with the limit for all daemons and with the one that is only for the MDS.
type observation struct {
	Few, Global, MDS snapshots
}

// judge returns the symptom that the retention kept the snapshots of the default limit of
// 100 only. A new snapshot can be there before the oldest one is deleted for it.
func judge(o observation) ([]string, error) {
	total, kept := o.MDS.Old+o.MDS.New, o.Few.Old+o.Few.New
	switch {
	case o.Few.New < 2 || kept != few && kept != few+1:
		return nil, fmt.Errorf("control not established: a retention of %d snapshots: %+v", few, o.Few)
	case o.Global.Old != old || o.Global.New < 2:
		return nil, fmt.Errorf("control not established: the limit for all daemons: %+v", o.Global)
	case o.MDS.New < 2:
		return nil, fmt.Errorf("condition not established: the schedule added %d snapshots", o.MDS.New)
	case o.MDS.Old == old:
		return nil, nil
	case total == 99 || total == 100:
		return []string{"the retention deletes snapshots that the limit of the MDS allows"}, nil
	}
	return nil, fmt.Errorf("the limit for the MDS: %+v", o.MDS)
}
