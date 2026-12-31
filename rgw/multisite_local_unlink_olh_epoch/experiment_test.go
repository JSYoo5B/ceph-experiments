package multisite_local_unlink_olh_epoch

import (
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestDeletes deletes old versions of an object in one zone while the other zone has a newer
// version that has not arrived yet.
func TestDeletes(t *testing.T) {
	// Given two objects with the versions 1 to 3 in both zones, and with a version 4 in the
	// master zone. The secondary zone cannot get it, because its link is cut. The second
	// object is the control and has no deletes.
	lab := harness.Start(t)
	master, secondary := lab.S3Client(lab.Zone("master").Gateway), lab.S3Client(lab.Zone("secondary").Gateway)
	createVersionedBucket(lab, master)
	deleted, control := &object{lab: lab, key: "deleted"}, &object{lab: lab, key: "control"}
	for range 3 {
		deleted.upload(master)
		control.upload(master)
	}
	for version := 1; version <= 3; version++ {
		deleted.waitVersion(secondary, version)
	}
	deleted.waitCurrent(secondary, 3)
	control.waitCurrent(secondary, 3)
	link := cutLink(lab, "secondary")
	deleted.upload(master)
	control.upload(master)

	// When a client of the secondary zone deletes the versions 1 and 2, and the secondary zone
	// then gets version 4.
	deleted.remove(secondary, 1)
	deleted.remove(secondary, 2)
	deleted.waitNoVersion(secondary, 1)
	deleted.waitNoVersion(secondary, 2)
	deleted.requireCurrent(secondary, 3)
	restoreLink(lab, link)
	deleted.waitVersion(secondary, 4)
	control.waitVersion(secondary, 4)

	// Then version 4 is the current one in both zones, as it is for the control. The defect is
	// reproduced if the secondary zone still returns version 3 after another minute.
	control.waitCurrent(secondary, 4)
	control.waitCurrent(master, 4)
	atSecondary, atMaster := deleted.pollCurrent(secondary, 4, time.Minute), deleted.current(master)
	switch {
	case atSecondary == "3" && atMaster == "4":
		lab.Reproduced("the secondary zone returns an older version than the master zone")
	case atSecondary == "4" && atMaster == "4":
		lab.NotReproduced()
	default:
		t.Fatalf("the secondary zone returns version %q, and the master zone version %q", atSecondary, atMaster)
	}
}
