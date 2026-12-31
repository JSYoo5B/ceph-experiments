package copy_from_leaves_stale_omap_on_recovered_replica

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const oldKeys = 50

// TestCopyWithoutReplicas copies an object without omap over one with an omap while the
// replicas are down.
func TestCopyWithoutReplicas(t *testing.T) {
	// Given three objects with an omap, each on three OSDs. As a control, one of them is
	// overwritten by the copy of an object without omap while all OSDs are up.
	lab := harness.Start(t)
	writeObject(lab, "source", 0)
	writeObject(lab, "source-omap", 1)
	for _, target := range []string{"target", "target-omap", "target-up"} {
		writeObject(lab, target, oldKeys)
		requireOmapKeys(lab, target, oldKeys)
	}
	copyObject(lab, "source", "target-up")
	acting := waitActiveOn(lab, 3)
	primary, replicas := acting[0], acting[1:]

	// When another one is overwritten by the same copy while both replicas are down, and the
	// replicas then recover. As a control, the third gets the copy of an object with an omap.
	stopOSDs(lab, replicas...)
	waitActiveOn(lab, 1)
	copyObject(lab, "source", "target")
	copyObject(lab, "source-omap", "target-omap")
	startOSDs(lab, replicas...)
	waitActiveOn(lab, 3)
	lab.WaitClean(lab.Site)

	// Then the replicas have the same omaps as the primary. The defect is reproduced if a
	// deep scrub finds another omap for the target and nothing else. A client never sees the
	// old keys, also not from a former replica, because the object is no longer marked as one
	// with an omap.
	inconsistent := deepScrub(lab)
	stopOSDs(lab, primary)
	waitActiveOn(lab, 2)
	requireOmapKeys(lab, "target", 0)
	requireOmapKeys(lab, "target-omap", 1)
	requireOmapKeys(lab, "target-up", 0)
	switch {
	case onlyOmapDiffers(inconsistent, "target"):
		lab.Reproduced("a deep scrub finds different omaps for the object that was overwritten by a copy")
	case len(inconsistent) == 0:
		lab.NotReproduced()
	default:
		t.Fatalf("the copies are neither equal nor differ only in the omap of the target: %+v", inconsistent)
	}
}
