package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
)

func TestImportRecords(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	write := func(path string, records ...experiment.Record) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		for _, r := range records {
			if err := r.Append(path); err != nil {
				t.Fatal(err)
			}
		}
	}
	found := []experiment.Finding{{Result: experiment.Reproduced}}
	early := experiment.Record{Time: "2026-01-01T00:00:00Z", Version: "19.2.0", Findings: found}
	known := experiment.Record{Time: "2026-01-02T00:00:00Z", Version: "19.2.0", Findings: found}
	write(recordsPath(root, "rbd/a"), known)
	source := recordsPath(dir, "rbd/a")
	write(source, known, early)

	for _, want := range []string{"rbd/a: 1 new\n", "rbd/a: 0 new\n"} {
		var out bytes.Buffer
		if err := importRecords(&out, root, dir, testCases()); err != nil || out.String() != want {
			t.Fatalf("%q, %v, want %q", out.String(), err, want)
		}
	}
	// An imported record can be older than the ones before it.
	got, err := experiment.LoadRecords(recordsPath(root, "rbd/a"))
	if err != nil || len(got) != 2 || got[0].Time != early.Time {
		t.Fatalf("%v, %v", got, err)
	}

	// The experiments can have changed since the run started. What still fits is
	// added.
	write(source, experiment.Record{Time: "2026-01-03T00:00:00Z", Findings: []experiment.Finding{{Defect: "other", Result: experiment.Reproduced}}})
	write(recordsPath(dir, "rbd/none"), early)
	var out bytes.Buffer
	if err := importRecords(&out, root, dir, testCases()); err != nil {
		t.Fatal(err)
	}
	const want = "rbd/a: left out the run of 2026-01-03T00:00:00Z: rbd/a/other: not in experiment.json\nrbd/a: 0 new\nrbd/none: left out, no such experiment\n"
	if out.String() != want {
		t.Errorf("got:\n%s", out.String())
	}
	if got, err := experiment.LoadRecords(recordsPath(root, "rbd/a")); err != nil || len(got) != 2 {
		t.Errorf("a record that does not fit was added: %v, %v", got, err)
	}
}
