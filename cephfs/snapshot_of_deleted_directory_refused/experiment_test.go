package snapshot_of_deleted_directory_refused

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestSnapshotOfDeletedDirectory reads a file in a snapshot after its directory has been
// deleted, as a client that may only use the directory with the snapshot.
func TestSnapshotOfDeletedDirectory(t *testing.T) {
	// Given the file /dir1/child/file, a snapshot of /dir1, and a client that may only use
	// /dir1. It can read the file and its copy in the snapshot.
	lab := harness.Start(t)
	makeFileAndSnapshot(lab, "/dir1", "child", "file", "before-delete")
	makeDirectory(lab, "/dir2")
	client := startClient(lab, "allow rw fsname=cephfs path=/dir1")
	requireMountRefused(t, readFile(lab, client, "/", "/dir1/child/file"))
	requireMountRefused(t, readFile(lab, client, "/dir2", "/"))
	requireIntact(t, readFile(lab, client, "/dir1", "/child/file"))
	requireIntact(t, readFile(lab, client, "/dir1", "/.snap/before-delete/child/file"))

	// When the client deletes /dir1/child.
	removeDirectory(lab, client, "/dir1", "/child", "file")
	requireDeleted(t, readFile(lab, client, "/dir1", "/child/file"))

	// Then it can still read the copy in the snapshot. The defect is reproduced if the MDS
	// refuses that.
	switch got := readFile(lab, client, "/dir1", "/.snap/before-delete/child/file"); got {
	case refused:
		lab.Reproduced("open and stat in the snapshot give EACCES after the deletion of the live directory")
	case intact:
		lab.NotReproduced()
	default:
		t.Fatalf("the file in the snapshot is neither intact nor refused: %+v", got)
	}
}
