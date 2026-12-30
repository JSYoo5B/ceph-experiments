package copy_from_leaves_stale_omap_on_recovered_replica_test

import (
	"fmt"
	"slices"
)

const (
	// target gets the copy of an object without omap while the replicas are down.
	target = "target"
	// targetOmap gets the copy of an object with one omap key while the replicas are down.
	targetOmap = "target-omap"
	// targetUp gets the copy of an object without omap while all OSDs are up.
	targetUp = "target-up"

	mismatch = "omap_digest_mismatch"
	oldKeys  = 50
)

// inconsistency is an object that a deep scrub found inconsistent.
type inconsistency struct {
	Object struct {
		Name string `json:"name"`
	} `json:"object"`
	Errors []string `json:"errors"`
}

// observation has what the deep scrub found, and the number of omap keys that the former
// replica lists for each target after the primary stopped.
type observation struct {
	Inconsistent []inconsistency
	Keys         map[string]int
}

// judge returns the symptom that the copies of the target have different omaps. The other
// targets are the controls and must be equal on all OSDs.
func judge(o observation) ([]string, error) {
	if o.Keys[targetOmap] != 1 || o.Keys[targetUp] != 0 {
		return nil, fmt.Errorf("control not established: the omap keys of the other targets: %+v", o)
	}
	switch {
	case o.Keys[target] != 0:
		// The object is no longer marked as one with an omap, so that no OSD lists its keys.
		return nil, fmt.Errorf("the former replica lists omap keys of the target: %+v", o)
	case len(o.Inconsistent) == 0:
		return nil, nil
	case len(o.Inconsistent) == 1 && o.Inconsistent[0].Object.Name == target && slices.Equal(o.Inconsistent[0].Errors, []string{mismatch}):
		return []string{"a deep scrub finds different omaps for the object that was overwritten by a copy"}, nil
	}
	return nil, fmt.Errorf("the copies are neither equal nor differ in the omap of the target: %+v", o)
}
