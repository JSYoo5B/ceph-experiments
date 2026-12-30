package force_promote_user_snap_crash_test

import (
	"fmt"
	"slices"
)

// snapshot is an entry of rbd snap ls.
type snapshot struct {
	Name      string
	Namespace struct {
		Type, State string
		Complete    *bool
	}
}

// copied reports whether the last snapshot is a complete mirror snapshot.
func copied(snapshots []snapshot) bool {
	if len(snapshots) == 0 {
		return false
	}
	last := snapshots[len(snapshots)-1].Namespace
	return last.Type == "mirror" && last.State == "non-primary" && last.Complete != nil && *last.Complete
}

// incomplete reports whether the last snapshot is an incomplete mirror snapshot, and
// whether there is a snapshot of the user before it exactly if there should be one.
func incomplete(snapshots []snapshot, withUser bool) bool {
	if len(snapshots) == 0 {
		return false
	}
	last := snapshots[len(snapshots)-1].Namespace
	return last.Type == "mirror" && last.State == "non-primary" && last.Complete != nil && !*last.Complete &&
		withUser == slices.ContainsFunc(snapshots, func(s snapshot) bool { return s.Name == userSnapshot })
}

// promotion is the exit status of rbd and the state of the image afterwards. AsSnapshot tells
// whether it has the data of its last complete mirror snapshot.
type promotion struct {
	Exit                int
	Primary, AsSnapshot bool
}

var promoted = promotion{Primary: true, AsSnapshot: true}

// judge returns the symptom that a signal ended rbd. The exit status is then 128 and the
// number of the signal: 6 for an uncaught exception or 11 for an invalid address.
func judge(p promotion) ([]string, error) {
	switch {
	case p == promoted:
		return nil, nil
	case (p.Exit == 128+6 || p.Exit == 128+11) && !p.Primary:
		return []string{"rbd crashes at a snapshot of the user during a forced promotion"}, nil
	}
	return nil, fmt.Errorf("the image with a snapshot of the user: %+v", p)
}
