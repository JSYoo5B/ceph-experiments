package caps_apply_to_every_filesystem

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type capsCase struct {
	// mdsCaps let the client read the filesystem readOnly.
	mdsCaps         string
	readOnly, other string
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestReadOnlyFilesystem writes to a filesystem that the MDS caps of the client only let it
// read, while they let it write to another one.
func TestReadOnlyFilesystem(t *testing.T) {
	// The cases share the cluster: each has a directory and a client of its own, and none
	// changes the cluster.
	lab := harness.Start(t)
	for name, c := range map[string]capsCase{
		"read A": {
			mdsCaps:  "allow r fsname=fs-a",
			readOnly: "fs-a", other: "fs-b",
			reproducesOnAffected: false,
		},
		"read A and write B": {
			mdsCaps:  "allow r fsname=fs-a, allow rw fsname=fs-b",
			readOnly: "fs-a", other: "fs-b",
			reproducesOnAffected: true,
		},
		"write B and read A": {
			mdsCaps:  "allow rw fsname=fs-b, allow r fsname=fs-a",
			readOnly: "fs-a", other: "fs-b",
			reproducesOnAffected: true,
		},
		"write A and read B": {
			mdsCaps:  "allow rw fsname=fs-a, allow r fsname=fs-b",
			readOnly: "fs-b", other: "fs-a",
			reproducesOnAffected: true,
		},
		"read B and write A": {
			mdsCaps:  "allow r fsname=fs-b, allow rw fsname=fs-a",
			readOnly: "fs-b", other: "fs-a",
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testReadOnlyFilesystem(lab.In(t), c) })
	}
}

func testReadOnlyFilesystem(lab *harness.Lab, c capsCase) {
	// Given a directory with a file on both filesystems in which everybody may write, and
	// a client with the MDS caps. Its OSD caps allow writes to both filesystems, so only
	// the MDS can refuse one.
	directory := makeSharedDirectory(lab, "fs-a", "fs-b")
	client := startClient(lab, c.mdsCaps, "allow rw tag cephfs data=fs-a, allow rw tag cephfs data=fs-b")

	// When the client reads the file, creates another one and makes a directory.
	got := tryAccess(lab, client, c.readOnly, directory)
	onOther := tryAccess(lab, client, c.other, directory)
	requireRead(lab.T, got)

	// Then it cannot write to the filesystem that it may only read. The defect is
	// reproduced if it can, because the caps for the other filesystem allow it.
	if !c.reproducesOnAffected {
		requireWritesRefused(lab.T, got)
		requireMountRefused(lab.T, onOther)
		return
	}
	requireWritesAllowed(lab.T, onOther)
	switch {
	case got.Create == "ok" && got.Mkdir == "ok":
		lab.Reproduced("a client writes to the filesystem that its MDS caps only let it read")
	case got.Create == "EACCES" && got.Mkdir == "EACCES":
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the writes to %s are neither allowed nor refused with EACCES: %+v", c.readOnly, got)
	}
}
