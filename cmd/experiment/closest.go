package main

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
)

// listClosest prints what is known about the version of the filter where
// experiment.json does not list it: the recorded results, or else the closest
// listed versions of the same release series. They are hints and not a status.
// The strongest come first: a recorded result, then the same status before and
// after the version. It reports whether it printed anything.
func listClosest(w io.Writer, root string, cases []experiment.Case, filter experiment.Filter) (bool, error) {
	any := filter
	any.Version, any.Status = "", ""
	var strong [3][]string
	elsewhere := 0
	for _, c := range byKind(cases) {
		if filter.Status != "" && c.Kind() == experiment.KindObservation {
			continue
		}
		records, err := experiment.LoadRecords(recordsPath(root, c.ID))
		if err != nil {
			return false, err
		}
		for _, rows := range byDefect(c.Rows(any)) {
			if slices.ContainsFunc(rows, func(r experiment.Row) bool { return r.Version == filter.Version }) {
				continue
			}
			row := rows[0]
			row.Version = filter.Version
			results, runs, _ := summarize(row, records)
			earlier, later := closest(rows, filter.Version)
			strength := 0
			known := "recorded " + strings.ReplaceAll(results, "<br>", ", ")
			if runs == 0 {
				if earlier == nil && later == nil {
					elsewhere++
					continue
				}
				if filter.Status != "" && !hasStatus(earlier, filter.Status) && !hasStatus(later, filter.Status) {
					continue
				}
				strength = 2
				if earlier != nil && later != nil && earlier.Status != "" && earlier.Status == later.Status {
					strength = 1
				}
				known = describe(earlier, "nothing earlier") + ", " + describe(later, "nothing later")
			}
			strong[strength] = append(strong[strength], fmt.Sprintf("%s\t%s\t%s", row.Name(), trackers(row.Refs), known))
		}
	}
	lines := slices.Concat(strong[:]...)
	if len(lines) > 0 {
		table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		fmt.Fprintf(table, "NO STATUS FOR %s\tTRACKER\tCLOSEST\n%s\n", filter.Version, strings.Join(lines, "\n"))
		if err := table.Flush(); err != nil {
			return false, err
		}
	}
	if elsewhere > 0 {
		if len(lines) > 0 {
			fmt.Fprintln(w)
		}
		fmt.Fprintf(w, "Not run on any %s.x version: %d\n", series(filter.Version), elsewhere)
	}
	return len(lines) > 0 || elsewhere > 0, nil
}

// closest returns the rows of the last version before and the first version
// after the given one in its release series. A correction reaches every series
// on its own, so other series say nothing. The rows are in the order of their
// versions.
func closest(rows []experiment.Row, version string) (earlier, later *experiment.Row) {
	for i, r := range rows {
		if series(r.Version) != series(version) {
			continue
		}
		switch order := experiment.CompareVersions(r.Version, version); {
		case order < 0:
			earlier = &rows[i]
		case order > 0 && later == nil:
			later = &rows[i]
		}
	}
	return earlier, later
}

// series is the major number of a version, which names a Ceph release.
func series(version string) string {
	major, _, _ := strings.Cut(version, ".")
	return major
}

func hasStatus(r *experiment.Row, status experiment.Status) bool {
	return r != nil && r.Status == status
}

func describe(r *experiment.Row, none string) string {
	if r == nil {
		return none
	}
	return strings.TrimSpace(string(r.Status) + " " + r.Version)
}

// byDefect splits the rows of one experiment by their defect.
func byDefect(rows []experiment.Row) [][]experiment.Row {
	var groups [][]experiment.Row
	for i, r := range rows {
		if i == 0 || r.Defect != rows[i-1].Defect {
			groups = append(groups, nil)
		}
		groups[len(groups)-1] = append(groups[len(groups)-1], r)
	}
	return groups
}
