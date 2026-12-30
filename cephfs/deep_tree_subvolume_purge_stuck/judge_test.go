package deep_tree_subvolume_purge_stuck_test

import "fmt"

// result is the removal of a subvolume.
type result struct {
	// Purged reports whether the trash became empty.
	Purged bool
	// RecursionError reports whether the log of the manager has such an error.
	RecursionError bool
}

// judge returns the symptom that the removed subvolume stays in the trash because
// of the RecursionError. Without it the trash must be empty.
func judge(deep result) ([]string, error) {
	switch deep {
	case result{RecursionError: true}:
		return []string{"the purge fails with a RecursionError and the removed subvolume stays in the trash"}, nil
	case result{Purged: true}:
		return nil, nil
	}
	return nil, fmt.Errorf("the purge neither failed with a RecursionError nor ended without one: %+v", deep)
}
