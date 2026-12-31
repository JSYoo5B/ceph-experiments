package uid_restricted_caps_lose_writes

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type writeCase struct {
	// directory belongs to the user 1000, and mdsCaps let a client write there.
	directory string
	mdsCaps   string
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestWrite writes a new file as the user 1000.
func TestWrite(t *testing.T) {
	// The cases share the cluster: each has a directory and a key of its own, and none
	// changes the cluster.
	lab := harness.Start(t)
	for name, c := range map[string]writeCase{
		"with a key for any user": {
			directory:            "/any-user",
			mdsCaps:              "allow r, allow rw path=/any-user",
			reproducesOnAffected: false,
		},
		"with a key for the user ID 1000": {
			directory:            "/one-user",
			mdsCaps:              "allow r, allow rw path=/one-user uid=1000 gids=1000",
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testWrite(lab.In(t), c) })
	}
}

func testWrite(lab *harness.Lab, c writeCase) {
	// Given a directory of the user 1000 and a key with the MDS capabilities.
	makeDirectory(lab, c.directory, 1000)
	client := createKey(lab, "mon", "allow r", "mds", c.mdsCaps, "osd", "allow rw")

	// When a client of this user writes 1 MiB to a new file and unmounts, and the
	// administrator reads the file.
	writeFile(lab, client, 1000, c.directory+"/file", 1<<20)
	got := readFile(lab, c.directory+"/file", 1<<20)

	// Then the file has its data. The defect is reproduced if it is empty, because the MDS
	// has dropped the new size that the client reported.
	if !c.reproducesOnAffected {
		requireComplete(lab.T, got, 1<<20)
		return
	}
	switch got {
	case file{Size: 0}:
		lab.Reproduced("writes of a client with MDS capabilities for one user ID are lost")
	case file{Size: 1 << 20, Right: true}:
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the file is neither empty nor complete: %+v", got)
	}
}
