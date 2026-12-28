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
	source := filepath.Join(dir, "results-rbd-a", experiment.RecordsName)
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

	write(source, experiment.Record{Time: "2026-01-03T00:00:00Z", Findings: []experiment.Finding{{Defect: "other", Result: experiment.Reproduced}}})
	if err := importRecords(&bytes.Buffer{}, root, dir, testCases()); err == nil {
		t.Error("accepted a finding that the manifest does not declare")
	}
	write(filepath.Join(dir, "results-rbd-none", experiment.RecordsName), early)
	if err := importRecords(&bytes.Buffer{}, root, dir, testCases()); err == nil {
		t.Error("accepted an unknown experiment")
	}
	if got, err := experiment.LoadRecords(recordsPath(root, "rbd/a")); err != nil || len(got) != 2 {
		t.Errorf("a failed import wrote records: %v, %v", got, err)
	}
}
