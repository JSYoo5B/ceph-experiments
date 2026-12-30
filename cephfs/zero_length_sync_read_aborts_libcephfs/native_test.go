package zero_length_sync_read_aborts_libcephfs_test

import (
	_ "embed"
	"fmt"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

//go:embed read.py
var readProgram string

// TestZeroLengthSyncRead reports whether a read of zero bytes with O_SYNC aborts
// the process of the client.
func TestZeroLengthSyncRead(t *testing.T) {
	// Given a client with written data that it has not flushed. It can read one byte
	// with O_SYNC, and zero bytes without it.
	lab := harness.Start(t)
	if r := read(t, lab, "sync", 1); r != (result{Unflushed: true, Output: "1"}) {
		t.Fatalf("control not established: one byte with O_SYNC: %+v", r)
	}
	if r := read(t, lab, "plain", 0); r != (result{Unflushed: true, Output: "0"}) {
		t.Fatalf("control not established: zero bytes without O_SYNC: %+v", r)
	}

	// When it reads zero bytes with O_SYNC.
	r := read(t, lab, "sync", 0)

	// Then an affected client flushes zero bytes first and aborts, and a fixed one
	// returns nothing.
	lab.Report(judge(r))
}

func read(t *testing.T, lab *harness.Lab, mode string, length int) result {
	t.Helper()
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Client, "python3", "-c", readProgram, lab.FS.FilesystemName, mode, fmt.Sprint(length))
	if err != nil {
		t.Fatal(err)
	}
	r := newResult(code, string(out))
	t.Logf("read of %d bytes, %s: %+v", length, mode, r)
	return r
}
