package fs_authorize_changes_existing_caps

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestAuthorize gives a client with other rights access to a filesystem.
func TestAuthorize(t *testing.T) {
	// Given a client with all rights on the monitors and with access to one namespace of the
	// pool tc-own. As the control, it can write there and change the configuration, and it
	// cannot write to the pool tc-other.
	lab := harness.Start(t)
	for _, pool := range []string{"tc-own", "tc-other"} {
		lab.Exec("ceph", "osd", "pool", "create", pool, "8")
	}
	lab.Exec("ceph", "auth", "get-or-create", client, "mon", monCaps, "osd", osdCaps, "-o", keyring)
	before, want := tryAccess(lab), access{OwnPool: true, ChangeConfig: true}
	if before != want {
		t.Fatalf("control not established: the client has the access %+v, want %+v", before, want)
	}

	// When it also gets access to a filesystem.
	authorized, _ := run(lab, "ceph", "fs", "authorize", "tc-fs", client, "/", "rw")

	// Then its other rights are as before. Releases without an update of an existing client
	// refuse the command. The defect is reproduced if the client can now write to all pools and
	// can no longer change the configuration, because the monitor drops parts of the old rights.
	got, after := readCaps(lab), tryAccess(lab)
	kept := has(got.Mon, monCaps) && has(got.OSD, osdCaps)
	switch {
	case authorized && !has(got.MDS, "allow rw fsname=tc-fs"):
		t.Fatalf("the client has no right for the filesystem: %+v", got)
	case authorized && !kept && after == access{OwnPool: true, OtherPool: true}:
		lab.Reproduced("the client can write to all pools and lost its rights on the monitors")
	case kept && after == want:
		lab.NotReproduced()
	default:
		t.Fatalf("the client has the capabilities %+v and the access %+v", got, after)
	}
}
