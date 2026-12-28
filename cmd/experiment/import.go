package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
)

// download fetches the records of a run of the Experiment workflow with gh and
// returns their directory.
func download(id string) (dir string, err error) {
	dir, err = os.MkdirTemp("", "experiment-import-")
	if err != nil {
		return "", err
	}
	command := exec.Command("gh", "run", "download", id, "--pattern", "results-*", "--dir", dir)
	command.Stderr = os.Stderr
	if err := command.Run(); err != nil {
		return "", errors.Join(fmt.Errorf("gh run download %s: %w", id, err), os.RemoveAll(dir))
	}
	return dir, nil
}

// artifact is the name that the workflow gives to the records of an experiment.
func artifact(id string) string { return "results-" + strings.ReplaceAll(id, "/", "-") }

// importRecords appends the records below dir that the repository at root does
// not have. It writes nothing unless it can read and check all of them.
func importRecords(w io.Writer, root, dir string, cases []experiment.Case) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	type addition struct {
		id      string
		records []experiment.Record
	}
	var additions []addition
	for _, entry := range entries {
		i := slices.IndexFunc(cases, func(c experiment.Case) bool { return artifact(c.ID) == entry.Name() })
		if i < 0 {
			return fmt.Errorf("%s belongs to no experiment", entry.Name())
		}
		c := cases[i]
		records, err := experiment.LoadRecords(filepath.Join(dir, entry.Name(), experiment.RecordsName))
		if err != nil {
			return err
		}
		known, err := experiment.LoadRecords(recordsPath(root, c.ID))
		if err != nil {
			return err
		}
		add := addition{id: c.ID}
		for _, r := range records {
			if slices.ContainsFunc(known, func(k experiment.Record) bool { return reflect.DeepEqual(k, r) }) {
				continue
			}
			if reasons := c.Check("", r.Findings); len(reasons) > 0 {
				return fmt.Errorf("%s of %s: %s", c.ID, r.Time, strings.Join(reasons, "; "))
			}
			add.records = append(add.records, r)
		}
		additions = append(additions, add)
	}
	for _, add := range additions {
		for _, r := range add.records {
			if err := r.Append(recordsPath(root, add.id)); err != nil {
				return err
			}
		}
		fmt.Fprintf(w, "%s: %d new\n", add.id, len(add.records))
	}
	return nil
}
