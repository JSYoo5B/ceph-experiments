package zero_length_sync_read_aborts_libcephfs_test

import (
	"fmt"
	"strings"
)

// aborted is the exit code of a process that SIGABRT ended.
const aborted = 134

// result is how the process of the client ended. Assertion is the condition of its
// failed assertion, if it has one, and Output what it printed otherwise. Unflushed tells
// whether the client had unflushed data of the file right before the read.
type result struct {
	ExitCode  int
	Unflushed bool
	Assertion string
	Output    string
}

func newResult(code int, output string) result {
	output, unflushed := strings.CutPrefix(output, "unflushed\n")
	if _, after, found := strings.Cut(output, "FAILED ceph_assert("); found {
		condition, _, _ := strings.Cut(after, "\n")
		return result{ExitCode: code, Unflushed: unflushed, Assertion: strings.TrimSuffix(strings.TrimSpace(condition), ")")}
	}
	return result{ExitCode: code, Unflushed: unflushed, Output: strings.TrimSpace(output)}
}

// judge returns the symptom that the process aborted because it had nothing to
// flush. Without it the read must have returned zero bytes.
func judge(r result) ([]string, error) {
	if !r.Unflushed {
		return nil, fmt.Errorf("condition not established: the client had no unflushed data: %+v", r)
	}
	switch r {
	case result{ExitCode: aborted, Unflushed: true, Assertion: "len > 0"}:
		return []string{"the process of the client aborts"}, nil
	case result{Unflushed: true, Output: "0"}:
		return nil, nil
	}
	return nil, fmt.Errorf("the read of zero bytes neither returned nor aborted on the length: %+v", r)
}
