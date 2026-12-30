package tell_down_mds_rank_client_abort_test

import (
	"slices"
	"testing"
)

func TestFailedRanks(t *testing.T) {
	if got := failedRanks(t, `{"mdsmap":{"failed":[0],"up":{}}}`); !slices.Equal(got, []int{0}) {
		t.Errorf("got %v", got)
	}
	if got := failedRanks(t, `{"mdsmap":{"failed":[],"up":{"mds_0":4}}}`); len(got) != 0 {
		t.Errorf("got %v", got)
	}
}

func TestJudge(t *testing.T) {
	const terminate = "terminate called after throwing an instance of 'std::out_of_range'\n"
	for name, c := range map[string]struct {
		command               command
		reproduced, wantError bool
	}{
		"it aborted":                     {command{134, terminate}, true, false},
		"it reported the rank as down":   {command{11, "Error EAGAIN: "}, false, false},
		"it found no such MDS":           {command{2, "Error ENOENT: "}, false, true},
		"it could not authenticate":      {command{13, "[errno 13] RADOS permission denied"}, false, true},
		"timeout could not run it":       {command{127, ""}, false, true},
		"the code of the error alone":    {command{11, ""}, false, true},
		"the text of the error alone":    {command{1, "Error EAGAIN: "}, false, true},
		"it aborted for another reason":  {command{134, "ceph_assert"}, false, true},
		"another signal":                 {command{139, ""}, false, true},
		"it succeeded":                   {command{0, "[]"}, false, true},
		"it did not end":                 {command{124, ""}, false, true},
		"an exception, but another code": {command{1, terminate}, false, true},
	} {
		symptoms, err := judge(c.command)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
