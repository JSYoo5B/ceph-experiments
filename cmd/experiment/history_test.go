package main

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
)

// testHistory has rbd/a with other code in "old" and with another manual in
// "manual", where it listed only 19.2.0. rgw/b came with HEAD.
func testHistory() *history {
	h := gitHistory()
	h.tree = func(commit string) (string, error) {
		tree, ok := map[string]string{
			"old":    "100644 blob 1\trbd/a/experiment_test.go\n100644 blob 2\trbd/a/README.md\n",
			"manual": "100644 blob 3\trbd/a/experiment_test.go\n100644 blob 2\trbd/a/README.md\n",
			"HEAD":   "100644 blob 9\tREADME.md\n100644 blob 3\trbd/a/experiment_test.go\n100644 blob 4\trbd/a/README.md\n100644 blob 5\trgw/b/testdata/x\n",
		}[commit]
		if !ok {
			return "", errors.New("no such commit")
		}
		return tree, nil
	}
	h.file = func(commit, name string) (string, error) {
		if commit != "manual" || name != "rbd/a/experiment.json" {
			return "", errors.New("no such file")
		}
		return `{"defects": [{"versions": {"19.2.0": "affected"}}]}`, nil
	}
	return h
}

func TestDue(t *testing.T) {
	root := t.TempDir()
	reproduced := []experiment.Finding{{Result: experiment.Reproduced}}
	for _, r := range []experiment.Record{
		{Time: "2026-01-01T00:00:00Z", Version: "19.2.0", Commit: "manual", Findings: reproduced},
		{Time: "2026-01-02T00:00:00Z", Version: "19.2.1", Commit: "old", Findings: reproduced},
		{Time: "2026-01-03T00:00:00Z", Version: "19.2.1", Commit: "gone", Findings: reproduced},
	} {
		if err := addRecord(root, "rbd/a", r); err != nil {
			t.Fatal(err)
		}
	}
	jobs := plan(testCases(), experiment.Filter{}, "")
	for name, tc := range map[string]struct {
		since   string
		pending bool
		want    []string
	}{
		"everything":             {"", false, []string{"rbd/a 19.2.0", "rbd/a 19.2.1", "rgw/b 20.2.0"}},
		"since other code":       {"old", false, []string{"rbd/a 19.2.0", "rbd/a 19.2.1", "rgw/b 20.2.0"}},
		"since another manual":   {"manual", false, []string{"rbd/a 19.2.1", "rgw/b 20.2.0"}},
		"pending":                {"", true, []string{"rbd/a 19.2.1", "rgw/b 20.2.0"}},
		"pending since a commit": {"manual", true, []string{"rbd/a 19.2.1", "rgw/b 20.2.0"}},
	} {
		left, err := due(slices.Clone(jobs), root, testHistory(), tc.since, tc.pending)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, j := range left {
			got = append(got, j.ID+" "+j.version)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %q", name, got)
		}
	}
	if _, err := due(jobs, root, testHistory(), "gone", false); err == nil {
		t.Error("accepted -since with an unknown commit")
	}
}

func TestIndex(t *testing.T) {
	root := t.TempDir()
	cases := testCases()
	cases[0].Title, cases[1].Title = "First", "Second"
	cases[0].Defects[0].Refs = append(cases[0].Defects[0].Refs, experiment.Ref{Tracker: 2, Relation: "backport"})
	// The affected version gave the wrong result, and the fixed one was only run
	// with other code. The last version is not in experiment.json.
	for version, commit := range map[string]string{"19.2.0": "HEAD", "19.2.1": "old", "19.2.2": "HEAD"} {
		r := experiment.Record{Time: "2026-01-01T00:00:00Z", Version: version, Commit: commit, Findings: []experiment.Finding{{Result: experiment.NotReproduced}}}
		if err := addRecord(root, "rbd/a", r); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if err := index(&out, root, cases, testHistory()); err != nil {
		t.Fatal(err)
	}
	const want = indexHead + "\n\n## Defects\n\n### Defects: rbd\n\n" +
		"| Experiment | Subject | Ceph Tracker | Affected | Not affected | Data |\n| --- | --- | --- | --- | --- | --- |\n" +
		"| [`rbd/a`](rbd/a/) | First | 1, 2 | 19.2.0 | 19.2.1 | 1 of 2 as expected, unexpected on 19.2.0, no status for 19.2.2, 1 by earlier code |\n\n" +
		"## Observations\n\n### Observations: rgw\n\n" +
		"| Experiment | Subject | Ceph Tracker | Versions | Data |\n| --- | --- | --- | --- | --- |\n" +
		"| [`rgw/b`](rgw/b/) | Second |  | 20.2.0 | 0 of 1, no data for 20.2.0 |\n"
	if out.String() != want {
		t.Errorf("got:\n%s", out.String())
	}
}
