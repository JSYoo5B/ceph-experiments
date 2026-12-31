package zero_length_sync_read_aborts_libcephfs

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type readCase struct {
	file   string
	length int
	// sync makes the client open the file with O_SYNC for the read.
	sync bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestReadOfUnflushedFile reads a file while the client has data of it that it has not
// flushed.
func TestReadOfUnflushedFile(t *testing.T) {
	// The cases share the cluster: each has a client process and a file of its own, and
	// none changes the cluster.
	lab := harness.Start(t)
	for name, c := range map[string]readCase{
		"one byte with O_SYNC": {
			file: "sync-1", length: 1, sync: true,
			reproducesOnAffected: false,
		},
		"zero bytes without O_SYNC": {
			file: "plain-0", length: 0, sync: false,
			reproducesOnAffected: false,
		},
		"zero bytes with O_SYNC": {
			file: "sync-0", length: 0, sync: true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testRead(lab.In(t), c) })
	}
}

func testRead(lab *harness.Lab, c readCase) {
	// Given the filesystem that the cases share. It needs no preparation.

	// When a client reads a file right after it has written to it. One Python program does
	// all of this, because the client has to hold the unflushed data:
	//  1. It opens the file for writing, and once more for reading.
	//  2. It writes 4 MiB without a flush.
	//  3. It reads with the length and the flag of the case.
	got := readAfterUnflushedWrite(lab, c.file, c.length, c.sync)
	requireUnflushed(lab.T, got)

	// Then it gets as many bytes as it has asked for. The defect is reproduced if the
	// process aborts, because the client cannot flush a range without a length.
	if !c.reproducesOnAffected {
		requireBytes(lab.T, got, c.length)
		return
	}
	switch got {
	case abortedWithoutLength:
		lab.Reproduced("the process of the client aborts")
	case returned(c.length):
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the read of %d bytes neither returned nor aborted on the length: %+v", c.length, got)
	}
}
