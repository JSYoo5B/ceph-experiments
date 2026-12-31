package group_snap_late_complete

import (
	"maps"
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type lateRecordCase struct {
	removeSnapshotFirst bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestLateCompleteRecord sends the record that completes a group snapshot once more.
func TestLateCompleteRecord(t *testing.T) {
	// The cases share the cluster: each has a group and an image of its own, and none
	// changes the cluster.
	lab := harness.Start(t)
	lab.Exec("rbd", "pool", "init", pool)
	for name, c := range map[string]lateRecordCase{
		"the snapshot still exists": {
			removeSnapshotFirst:  false,
			reproducesOnAffected: false,
		},
		"the snapshot has been removed": {
			removeSnapshotFirst:  true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testLateRecord(lab.In(t), c) })
	}
}

func testLateRecord(lab *harness.Lab, c lateRecordCase) {
	// Given a group with one image and the complete snapshots "healthy" and "victim".
	group := createGroupWithImage(lab)
	createSnapshot(lab, group, "healthy")
	createSnapshot(lab, group, "victim")
	requireSnapshots(lab.T, readGroup(lab, group), "healthy", "victim")
	record := readCompleteRecord(lab, group, "victim")

	// When the COMPLETE record of "victim" arrives late, also after the removal of the
	// snapshot.
	if c.removeSnapshotFirst {
		removeSnapshot(lab, group, "victim")
		requireSnapshots(lab.T, readGroup(lab, group), "healthy")
	}
	before := readGroup(lab, group)
	status := sendRecord(lab, group, record)
	after := readGroup(lab, group)

	// Then nothing changes. The defect is reproduced if the group has the record of the
	// removed snapshot again, which the image does not have.
	if !c.reproducesOnAffected {
		requireAccepted(lab.T, status)
		requireSame(lab.T, after, before)
		return
	}
	requireSameImageSnapshots(lab.T, after, before)
	recordIsBack := maps.Equal(after.Header, before.headerWith(record))
	switch {
	case status == 0 && recordIsBack && after.ListError == einval:
		lab.Reproduced("listing rejected the orphan record with EINVAL")
	case status == 0 && recordIsBack && slices.Equal(after.Listed, []string{"healthy", "victim"}):
		lab.Reproduced("removed snapshot listed again without its order entry")
	case (status == 0 || status == -einval) && after.equal(before):
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the late record has the status %d and changed the group in another way: %+v, before %+v", status, after, before)
	}
}
