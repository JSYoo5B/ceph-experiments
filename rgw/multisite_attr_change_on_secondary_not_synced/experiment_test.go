package multisite_attr_change_on_secondary_not_synced

import (
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestAttributeChangeOnReplica changes the tag and the access rights of an object in the zone
// that got it by replication.
func TestAttributeChangeOnReplica(t *testing.T) {
	// Given three public objects with a tag that both zones have. Two were stored in the
	// first zone, and one in the second.
	lab := harness.Start(t)
	z := connectZones(lab)
	createBucket(lab, z)
	initial, changed := attributes{Tag: "old", Public: true}, attributes{Tag: "new", Public: false}
	store(lab, z, "first", "replica", initial)
	store(lab, z, "first", "stored-in-first", initial)
	store(lab, z, "second", "stored-in-second", initial)
	waitForAttributes(lab, z, "second", "replica", initial)
	waitForAttributes(lab, z, "second", "stored-in-first", initial)
	waitForAttributes(lab, z, "first", "stored-in-second", initial)

	// When "replica" gets another tag and becomes private in the second zone. The other
	// objects are changed the same way after it, each in the zone where it was stored, and
	// these changes reach the other zone.
	change(lab, z, "second", "replica", changed)
	change(lab, z, "first", "stored-in-first", changed)
	change(lab, z, "second", "stored-in-second", changed)
	waitForAttributes(lab, z, "second", "stored-in-first", changed)
	waitForAttributes(lab, z, "first", "stored-in-second", changed)

	// Then the change of "replica" has reached the first zone too, for which it gets one
	// minute more. The defect is reproduced if this zone still has the old tag and access
	// rights.
	got := readWithin(lab, z, time.Minute, "first", "replica", changed)
	requireAttributes(lab, z, "second", "replica", changed)
	switch got {
	case initial:
		lab.Reproduced("a change of tags and access rights in the second zone does not reach the first")
	case changed:
		lab.NotReproduced()
	default:
		t.Fatalf("the first zone has neither the old nor the new attributes: %+v", got)
	}
}
