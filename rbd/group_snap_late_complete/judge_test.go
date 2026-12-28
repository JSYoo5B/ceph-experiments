package group_snap_late_complete_test

import (
	"fmt"
	"maps"
	"slices"
)

// Listing entries have already been matched to the original IDs and
// complete states. The maps contain every key and value of the header.
type observation struct {
	Return, Exit                    *int
	Removed, After                  map[string]string
	VictimID, HealthyID, Payload    string
	Listed, Members, ControlMembers []string
}

func judge(o observation) ([]string, error) {
	if o.Return == nil || o.Exit == nil || o.VictimID == "" || o.HealthyID == "" || o.Payload == "" {
		return nil, fmt.Errorf("missing update or snapshot data")
	}
	if !slices.Equal(o.Members, []string{"healthy"}) || !slices.Equal(o.ControlMembers, []string{"healthy"}) {
		return nil, fmt.Errorf("unexpected member snapshots: late=%v control=%v", o.Members, o.ControlMembers)
	}
	if o.Removed["snapshot_"+o.HealthyID] == "" || o.Removed["snap_order_"+o.HealthyID] == "" {
		return nil, fmt.Errorf("incomplete observation: %+v", o)
	}
	key := "snapshot_" + o.VictimID
	_, record := o.Removed[key]
	_, order := o.Removed["snap_order_"+o.VictimID]
	if record || order {
		return nil, fmt.Errorf("victim still present after removal")
	}
	if *o.Return != 0 && *o.Return != -22 {
		return nil, fmt.Errorf("late update returned %d", *o.Return)
	}
	if *o.Exit == 0 && slices.Equal(o.Listed, []string{"healthy"}) && maps.Equal(o.After, o.Removed) {
		return nil, nil
	}
	orphan := maps.Clone(o.Removed)
	orphan[key] = o.Payload
	if *o.Return == 0 && maps.Equal(o.After, orphan) {
		if *o.Exit == 22 && o.Listed == nil {
			return []string{"listing rejected the orphan record with EINVAL"}, nil
		}
		if *o.Exit == 0 && (slices.Equal(o.Listed, []string{"healthy", "victim"}) || slices.Equal(o.Listed, []string{"victim", "healthy"})) {
			return []string{"removed snapshot listed again without its order entry"}, nil
		}
	}
	return nil, fmt.Errorf("inconsistent late update or failed listing: return=%d exit=%d observation=%+v", *o.Return, *o.Exit, o)
}
