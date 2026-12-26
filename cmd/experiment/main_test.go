package main

import (
	"errors"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
)

func TestJudge(t *testing.T) {
	const line = "    x_test.go:1: EXPERIMENT_RESULT case=a result=REPRODUCED image=i symptoms=[\"s\"]\n"
	affected := experiment.Run{Role: experiment.Affected, Want: map[string]experiment.Result{"a": experiment.Reproduced}}
	fixed := experiment.Run{Role: experiment.Fixed, Want: map[string]experiment.Result{"a": experiment.NotReproduced}}
	observe := experiment.Run{Role: experiment.Observe}
	for name, tc := range map[string]struct {
		run  experiment.Run
		log  string
		err  error
		fail bool
	}{
		"required result":     {affected, line, nil, false},
		"wrong result":        {fixed, line, nil, true},
		"no result":           {affected, "PASS\n", nil, true},
		"failed after result": {affected, line, errors.New("exit status 1"), true},
		"observed":            {observe, "PASS\n", nil, false},
		"observe skipped":     {observe, "--- SKIP: TestX (0.00s)\nPASS\n", nil, true},
	} {
		if _, reasons := judge(tc.run, tc.log, tc.err); (len(reasons) > 0) != tc.fail {
			t.Errorf("%s: %v", name, reasons)
		}
	}
}
