package create_crashes_client_when_async_dirops_disabled

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestCreateWithoutAsyncDirops creates files on a mount of ceph-fuse after the MDS has
// stopped allowing asynchronous directory operations.
func TestCreateWithoutAsyncDirops(t *testing.T) {
	// Given a mount of ceph-fuse on which a program can create 1000 files. The MDS allows
	// asynchronous directory operations, which is the default.
	lab := harness.Start(t)
	client := mountWithFUSE(lab, "/mnt")
	requireAllCreated(t, createFiles(lab, client, "/mnt/before", 1000), 1000)

	// When the MDS does not allow them any more, and the program creates another 1000 files
	// on the same mount.
	lab.Exec("ceph", "config", "set", "mds", "mds_allow_async_dirops", "false")
	waitMDSOption(lab, "mds_allow_async_dirops", "false")
	got := createFiles(lab, client, "/mnt/after", 1000)

	// Then it can create all of them. The defect is reproduced if a create fails, because
	// ceph-fuse cannot decode the short reply of the MDS and has aborted.
	switch {
	case got.Created < 1000 && got.Error != "" && !got.Running && got.Aborted && got.Undecoded:
		lab.Reproduced("ceph-fuse cannot decode the reply to a create and aborts")
	case got == allCreated(1000):
		lab.NotReproduced()
	default:
		t.Fatalf("the creates neither succeed nor end with an abort of ceph-fuse at the reply: %+v", got)
	}
}
