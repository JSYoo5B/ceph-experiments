package main

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
)

const indexHead = `# Experiments

The Experiment workflow writes this file. Do not edit it. Search it for a
tracker number, a Ceph version or a word of the subject. A version that is not
listed was not run. It is unknown, not unaffected.

"Data" says for how many of the listed versions results.jsonl has a result of
the present code. It names the versions whose last result is not the expected
one.`

// index prints INDEX.md: a row for each defect and observation, by kind and
// service.
func index(w io.Writer, root string, cases []experiment.Case, h *history) error {
	headers := map[experiment.Kind]string{
		experiment.KindDefect:      "| Experiment | Subject | Ceph Tracker | Affected | Not affected | Data |\n| --- | --- | --- | --- | --- | --- |",
		experiment.KindObservation: "| Experiment | Subject | Ceph Tracker | Versions | Data |\n| --- | --- | --- | --- | --- |",
	}
	titles := map[experiment.Kind]string{experiment.KindDefect: "Defects", experiment.KindObservation: "Observations"}
	out := []string{indexHead}
	var kind experiment.Kind
	var service string
	for _, c := range byKind(cases) {
		if c.Kind() != kind {
			kind, service = c.Kind(), ""
			out = append(out, "", "## "+titles[kind])
		}
		if s, _, _ := strings.Cut(c.ID, "/"); s != service {
			service = s
			out = append(out, "", "### "+titles[kind]+": "+service, "", headers[kind])
		}
		records, err := experiment.LoadRecords(recordsPath(root, c.ID))
		if err != nil {
			return err
		}
		data := recorded(c, records, h)
		if kind == experiment.KindObservation {
			out = append(out, fmt.Sprintf("| [`%s`](%s/) | %s | %s | %s | %s |", c.ID, c.ID, c.Title, numbers(c.Refs), of(c.Rows(experiment.Filter{}), ""), data))
			continue
		}
		for _, d := range c.Defects {
			rows := slices.DeleteFunc(c.Rows(experiment.Filter{}), func(r experiment.Row) bool { return r.Defect != d.Name })
			subject := c.Title
			if d.Title != "" {
				subject += ": " + d.Title
			}
			out = append(out, fmt.Sprintf("| [`%s`](%s/) | %s | %s | %s | %s | %s |", rows[0].Name(), c.ID, subject, numbers(d.Refs),
				of(rows, experiment.Affected), of(rows, experiment.Before, experiment.Fixed), data))
		}
	}
	_, err := fmt.Fprintln(w, strings.Join(out, "\n"))
	return err
}

// recorded says how much of the experiment has results of its present code.
func recorded(c experiment.Case, records []experiment.Record, h *history) string {
	var versions, unexpected []string
	for _, r := range c.Rows(experiment.Filter{}) {
		versions = append(versions, r.Version)
	}
	slices.SortFunc(versions, experiment.CompareVersions)
	versions = slices.Compact(versions)
	have := 0
	for _, version := range versions {
		r := h.current(records, c.ID, version)
		if r == nil {
			continue
		}
		have++
		if len(c.Check(version, r.Findings)) > 0 {
			unexpected = append(unexpected, version)
		}
	}
	data := fmt.Sprintf("%d of %d", have, len(versions))
	if len(unexpected) > 0 {
		data += ", unexpected on " + strings.Join(unexpected, " ")
	}
	return data
}

// numbers lists each tracker number once.
func numbers(refs []experiment.Ref) string {
	var list []string
	for _, ref := range refs {
		if number := fmt.Sprint(ref.Tracker); !slices.Contains(list, number) {
			list = append(list, number)
		}
	}
	return strings.Join(list, ", ")
}

// of lists the versions of the rows with one of the statuses.
func of(rows []experiment.Row, statuses ...experiment.Status) string {
	var list []string
	for _, r := range rows {
		if slices.Contains(statuses, r.Status) {
			list = append(list, r.Version)
		}
	}
	return strings.Join(list, " ")
}
