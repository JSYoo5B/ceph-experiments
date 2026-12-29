package main

import (
	"bytes"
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
		"observed":            {observe, `EXPERIMENT_OBSERVATION {"name":"key","value":"kept"}` + "\n", nil, false},
		"nothing observed":    {observe, "PASS\n", nil, true},
		"observe skipped":     {observe, "--- SKIP: TestX (0.00s)\nPASS\n", nil, true},
	} {
		if _, _, reasons := judge(tc.job, tc.log, tc.err); (len(reasons) > 0) != tc.fail {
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
		"kind":                     {experiment.Filter{Kind: experiment.KindObservation}, "", []string{"rgw/b@20.2.0"}},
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

func TestCompare(t *testing.T) {
	kept, deleted := []experiment.Observation{{Name: "key", Value: "kept"}}, []experiment.Observation{{Name: "key", Value: "deleted"}}
	records := []experiment.Record{
		{Version: "20.2.0", Observations: deleted},
		{Version: "19.2.5", Observations: kept},
		{Version: "21.2.0", Observations: kept},
		{Image: "local", Observations: kept},
	}
	for name, tc := range map[string]struct {
		version string
		now     []experiment.Observation
		want    string
	}{
		"same version":    {"19.2.5", kept, "same as 19.2.5"},
		"earlier version": {"20.2.10", kept, "differs from 20.2.0: was key: deleted; now key: kept"},
		"no earlier one":  {"18.2.8", kept, "nothing to compare with"},
		"image":           {"", kept, "nothing to compare with"},
	} {
		if got := compare(tc.version, tc.now, records); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

func TestListSeparatesKinds(t *testing.T) {
	var out bytes.Buffer
	if err := list(&out, testCases(), experiment.Filter{}, false); err != nil {
		t.Fatal(err)
	}
	const want = "DEFECT  TRACKER  VERSIONS\nrbd/a   1        affected 19.2.0; fixed 19.2.1\n\n" +
		"OBSERVATION  TRACKER  VERSIONS\nrgw/b        -        20.2.0\n"
	if out.String() != want {
		t.Errorf("got:\n%s", out.String())
	}
}

func TestIndexSeparatesKinds(t *testing.T) {
	cases := testCases()
	cases[0].Title, cases[1].Title = "First", "Second"
	cases[0].Defects[0].Refs = append(cases[0].Defects[0].Refs, experiment.Ref{Tracker: 2, Relation: "backport"})
	var out bytes.Buffer
	if err := index(&out, cases); err != nil {
		t.Fatal(err)
	}
	const header = "| Experiment | Subject | Ceph Tracker |\n| --- | --- | --- |\n"
	const want = "# Experiments\n\n## Defects\n\nEach decides which versions have a defect.\n\n" +
		header + "| [`rbd/a`](rbd/a/) | First | 1 |\n\n" +
		"## Observations\n\nEach records how versions behave, without a known defect.\n\n" +
		header + "| [`rgw/b`](rgw/b/) | Second |  |\n"
	if out.String() != want {
		t.Errorf("got:\n%s", out.String())
	}
}
