package tell_down_mds_rank_client_abort_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// aborted is the exit code of a command that SIGABRT ended.
const aborted = 128 + 6

// timedOut is the exit code of timeout for a command that did not end.
const timedOut = 124

// command is the exit code and the output of a ceph command.
type command struct {
	Exit   int
	Output string
}

// failedRanks returns the failed ranks in the description of a filesystem.
func failedRanks(t *testing.T, document string) []int {
	t.Helper()
	var fs struct {
		Map struct {
			Failed []int `json:"failed"`
		} `json:"mdsmap"`
	}
	if err := json.Unmarshal([]byte(document), &fs); err != nil {
		t.Fatalf("%v: %s", err, document)
	}
	return fs.Map.Failed
}

// judge returns the symptom that the command aborted on the exception for an
// unknown rank. Without it the command must report an error.
func judge(c command) ([]string, error) {
	switch {
	case c.Exit == aborted && strings.Contains(c.Output, "std::out_of_range"):
		return []string{"the ceph command aborted"}, nil
	case c.Exit == 0 || c.Exit == timedOut || c.Exit > 128 || strings.Contains(c.Output, "terminate called"):
		return nil, fmt.Errorf("the command neither aborted on the rank nor reported an error: %+v", c)
	}
	return nil, nil
}
