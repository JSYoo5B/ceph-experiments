package zero_length_sync_read_aborts_libcephfs

import (
	_ "embed"
	"strconv"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// readProgram is one client that writes a file and reads it before it has flushed it.
//
//go:embed read_after_unflushed_write.py
var readProgram string

// result is how the process of the client ended. Assertion is the condition of its
// failed assertion, if it has one, and Output what it printed otherwise. Unflushed tells
// whether the client had unflushed data of the file right before the read.
type result struct {
	ExitCode  int
	Unflushed bool
	Assertion string
	Output    string
}

// abortedWithoutLength is the end of a process that SIGABRT ended after the assertion that
// a range has a length.
var abortedWithoutLength = result{ExitCode: 134, Unflushed: true, Assertion: "len > 0"}

// returned is the end of a process whose read returned this number of bytes.
func returned(length int) result {
	return result{Unflushed: true, Output: strconv.Itoa(length)}
}

func readAfterUnflushedWrite(lab *harness.Lab, file string, length int, sync bool) result {
	lab.T.Helper()
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Client, "python3", "-c", readProgram,
		lab.FS.FilesystemName, file, strconv.Itoa(length), strconv.FormatBool(sync))
	if err != nil {
		lab.T.Fatal(err)
	}
	got := newResult(code, string(out))
	lab.T.Logf("read of %d bytes, O_SYNC %t: %+v", length, sync, got)
	return got
}

func newResult(code int, output string) result {
	output, unflushed := strings.CutPrefix(output, "unflushed\n")
	if _, after, found := strings.Cut(output, "FAILED ceph_assert("); found {
		condition, _, _ := strings.Cut(after, "\n")
		return result{ExitCode: code, Unflushed: unflushed, Assertion: strings.TrimSuffix(strings.TrimSpace(condition), ")")}
	}
	return result{ExitCode: code, Unflushed: unflushed, Output: strings.TrimSpace(output)}
}

func requireUnflushed(t *testing.T, r result) {
	t.Helper()
	if !r.Unflushed {
		t.Fatalf("condition not established: the client had no unflushed data: %+v", r)
	}
}

func requireBytes(t *testing.T, r result, length int) {
	t.Helper()
	if r != returned(length) {
		t.Fatalf("control not established: the read of %d bytes: %+v", length, r)
	}
}
