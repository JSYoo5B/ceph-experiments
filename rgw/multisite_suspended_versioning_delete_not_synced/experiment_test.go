package multisite_suspended_versioning_delete_not_synced

import (
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type deleteCase struct {
	bucket            string
	suspendVersioning bool
	// left is what a delete without a version ID leaves of the object.
	left []version
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestDeleteSync deletes an object in the first zone of a bucket that both zones have.
func TestDeleteSync(t *testing.T) {
	// The cases share the clusters: each has its own bucket, and none changes the zones.
	lab := harness.Start(t)
	for name, c := range map[string]deleteCase{
		"the bucket never had versioning": {
			bucket: "tc-never", suspendVersioning: false,
			left:                 nil,
			reproducesOnAffected: false,
		},
		"versioning is suspended": {
			bucket: "tc-suspended", suspendVersioning: true,
			left:                 []version{{Marker: true, Null: true}},
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testDelete(t, lab.In(t), c) })
	}
}

func testDelete(t *testing.T, lab *harness.Lab, c deleteCase) {
	// Given an object that was written in the first zone and that both zones have.
	first, second := newZone(lab, "first"), newZone(lab, "second")
	first.createBucket(lab, c.bucket)
	second.waitForBucket(lab, c.bucket)
	if c.suspendVersioning {
		first.setVersioning(lab, c.bucket, "Enabled")
		first.setVersioning(lab, c.bucket, "Suspended")
		second.waitForVersioning(lab, c.bucket, "Suspended")
	}
	first.writeObject(lab, c.bucket)
	second.waitForObject(lab, c.bucket)

	// When it is deleted without a version ID in the first zone, and the second one does not
	// return it any more either.
	first.deleteObject(lab, c.bucket)
	second.waitForNoObject(lab, c.bucket)
	requireVersions(t, first.versions(lab, c.bucket), c.left)

	// Then the second zone has the same versions as the first one. The defect is reproduced if
	// it has a marker with an ID of its own, and the object is still there below it.
	got := second.versions(lab, c.bucket)
	readable := second.hasNullVersion(lab, c.bucket)
	if !c.reproducesOnAffected {
		requireVersions(t, got, c.left)
		return
	}
	kept := []version{{Marker: true, Null: false}, {Marker: false, Null: true}}
	switch {
	case slices.Equal(got, kept) && readable:
		lab.Reproduced("the second zone keeps an object that was deleted while versioning is suspended")
	case slices.Equal(got, c.left) && !readable:
		lab.NotReproduced()
	default:
		t.Fatalf("the second zone neither keeps the object nor has the marker of the first zone: %+v, data readable: %t", got, readable)
	}
}
