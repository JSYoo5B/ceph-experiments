package main

import (
	"bytes"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
)

func TestListClosest(t *testing.T) {
	const affected, fixed = experiment.Affected, experiment.Fixed
	defect := func(id string, versions map[string]experiment.Status) experiment.Case {
		return experiment.Case{ID: id, Manifest: experiment.Manifest{Defects: []experiment.Defect{{Refs: []experiment.Ref{{Tracker: 1}}, Versions: versions}}}}
	}
	cases := []experiment.Case{
		defect("rbd/between", map[string]experiment.Status{"19.2.3": affected, "19.2.9": affected, "19.2.10": fixed}),
		defect("rbd/boundary", map[string]experiment.Status{"19.2.3": affected, "19.2.9": fixed}),
		defect("rbd/fixed", map[string]experiment.Status{"18.2.0": affected, "19.2.3": fixed}),
		defect("rbd/listed", map[string]experiment.Status{"19.2.7": affected}),
		defect("rbd/other", map[string]experiment.Status{"18.2.0": affected, "20.2.0": affected}),
		defect("rbd/recorded", map[string]experiment.Status{"18.2.0": affected}),
		{ID: "rgw/observed", Manifest: experiment.Manifest{Observe: []string{"19.2.8"}}},
	}
	root := t.TempDir()
	r := experiment.Record{Time: "2026-01-01T00:00:00Z", Version: "19.2.7", Findings: []experiment.Finding{{Result: experiment.Reproduced}}}
	if err := addRecord(root, "rbd/recorded", r); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		filter experiment.Filter
		want   string
	}{
		"any status": {experiment.Filter{Version: "19.2.7"}, `DEFECT      TRACKER  VERSIONS
rbd/listed  1        affected 19.2.7

NO STATUS FOR 19.2.7  TRACKER  CLOSEST
rbd/recorded          1        recorded REPRODUCED
rbd/between           1        affected 19.2.3, affected 19.2.9
rbd/boundary          1        affected 19.2.3, fixed 19.2.9
rbd/fixed             1        fixed 19.2.3, nothing later
rgw/observed          -        nothing earlier, 19.2.8

No result on any 19.x version: 1
`},
		// The result of a run without a status is worth a look for any status.
		"affected": {experiment.Filter{Version: "19.2.7", Status: affected}, `DEFECT      TRACKER  VERSIONS
rbd/listed  1        affected 19.2.7

NO STATUS FOR 19.2.7  TRACKER  CLOSEST
rbd/recorded          1        recorded REPRODUCED
rbd/between           1        affected 19.2.3, affected 19.2.9
rbd/boundary          1        affected 19.2.3, fixed 19.2.9

No result on any 19.x version: 1
`},
		"nothing listed": {experiment.Filter{Version: "19.2.7", Names: []string{"rbd/between"}}, `NO STATUS FOR 19.2.7  TRACKER  CLOSEST
rbd/between           1        affected 19.2.3, affected 19.2.9
`},
		// A result of a version that is not listed counts for its neighbours, too.
		"next to a recorded version": {experiment.Filter{Version: "19.2.8", Status: affected, Names: []string{"rbd/recorded", "rbd/fixed"}}, `NO STATUS FOR 19.2.8  TRACKER  CLOSEST
rbd/recorded          1        recorded REPRODUCED 19.2.7, nothing later
`},
		"other series only": {experiment.Filter{Version: "19.2.7", Names: []string{"rbd/other"}}, "No result on any 19.x version: 1\n"},
	} {
		var out bytes.Buffer
		if err := list(&out, root, cases, tc.filter, false); err != nil {
			t.Errorf("%s: %v", name, err)
		} else if out.String() != tc.want {
			t.Errorf("%s: got:\n%s", name, out.String())
		}
	}
	if err := list(&bytes.Buffer{}, root, cases, experiment.Filter{Version: "19.2.7", Status: experiment.Before, Names: []string{"rbd/between"}}, false); err == nil {
		t.Error("found a version before the defect where there is none")
	}
}
