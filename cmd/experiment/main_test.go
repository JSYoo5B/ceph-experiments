package main

import (
	"errors"
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
)

func testCases() []experiment.Case {
	return []experiment.Case{
		{ID: "rbd/a", Manifest: experiment.Manifest{Defects: []experiment.Defect{{
			Refs:     []experiment.Ref{{Tracker: 1}},
			Versions: map[string]experiment.Status{"19.2.0": experiment.Affected, "19.2.1": experiment.Fixed},
		}}}},
		{ID: "rgw/b", Manifest: experiment.Manifest{Observe: []string{"20.2.0"}}},
	}
}

func TestJudge(t *testing.T) {
	const line = `    x_test.go:1: EXPERIMENT_RESULT {"result":"REPRODUCED","image":"i","symptoms":["s"]}` + "\n"
	cases := testCases()
	affected, fixed := job{cases[0], "19.2.0", "i"}, job{cases[0], "19.2.1", "i"}
	image, observe := job{cases[0], "", "i"}, job{cases[1], "20.2.0", "i"}
	for name, tc := range map[string]struct {
		job  job
		log  string
		err  error
		fail bool
	}{
		"required result":     {affected, line, nil, false},
		"wrong result":        {fixed, line, nil, true},
		"no result":           {affected, "PASS\n", nil, true},
		"failed after result": {affected, line, errors.New("exit status 1"), true},
		"any image":           {image, line, nil, false},
		"observed":            {observe, "PASS\n", nil, false},
		"observe skipped":     {observe, "--- SKIP: TestX (0.00s)\nPASS\n", nil, true},
	} {
		if _, reasons := judge(tc.job, tc.log, tc.err); (len(reasons) > 0) != tc.fail {
			t.Errorf("%s: %v", name, reasons)
		}
	}
}

func TestPlan(t *testing.T) {
	for name, tc := range map[string]struct {
		filter experiment.Filter
		image  string
		want   []string
	}{
		"every version":            {experiment.Filter{Names: []string{"rbd/a"}}, "", []string{"rbd/a@19.2.0", "rbd/a@19.2.1"}},
		"status":                   {experiment.Filter{Status: experiment.Fixed}, "", []string{"rbd/a@19.2.1"}},
		"new version":              {experiment.Filter{Version: "20.2.0"}, "", []string{"rbd/a@20.2.0", "rgw/b@20.2.0"}},
		"new version of a tracker": {experiment.Filter{Version: "20.2.0", Tracker: 1}, "", []string{"rbd/a@20.2.0"}},
		"version with a status":    {experiment.Filter{Version: "20.2.0", Status: experiment.Affected}, "", nil},
		"image":                    {experiment.Filter{Service: "rbd"}, "local", []string{"rbd/a@"}},
	} {
		var got []string
		for _, j := range plan(testCases(), tc.filter, tc.image) {
			got = append(got, j.ID+"@"+j.version)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}
