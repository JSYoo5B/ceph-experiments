package main

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
)

// importRecords appends the records below dir, which "run -record" wrote, that
// the repository at root does not have. It leaves out and names the records
// that do not fit the present experiments, because these can have changed
// since the run started.
func importRecords(w io.Writer, root, dir string, cases []experiment.Case) error {
	paths, err := filepath.Glob(recordsPath(dir, "*/*"))
	if err != nil {
		return err
	}
	for _, path := range paths {
		id, err := filepath.Rel(dir, filepath.Dir(path))
		if err != nil {
			return err
		}
		id = filepath.ToSlash(id)
		i := slices.IndexFunc(cases, func(c experiment.Case) bool { return c.ID == id })
		if i < 0 {
			fmt.Fprintf(w, "%s: left out, no such experiment\n", id)
			continue
		}
		records, err := experiment.LoadRecords(path)
		if err != nil {
			return err
		}
		known, err := experiment.LoadRecords(recordsPath(root, id))
		if err != nil {
			return err
		}
		added := 0
		for _, r := range records {
			if slices.ContainsFunc(known, func(k experiment.Record) bool { return reflect.DeepEqual(k, r) }) {
				continue
			}
			if reasons := cases[i].Check("", r.Findings); len(reasons) > 0 {
				fmt.Fprintf(w, "%s: left out the run of %s: %s\n", id, r.Time, strings.Join(reasons, "; "))
				continue
			}
			if err := addRecord(root, id, r); err != nil {
				return errors.Join(fmt.Errorf("%s", id), err)
			}
			added++
		}
		fmt.Fprintf(w, "%s: %d new\n", id, added)
	}
	return nil
}
