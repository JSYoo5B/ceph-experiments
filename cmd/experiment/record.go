package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
)

// host is what the records of one runner process have in common.
type host struct{ commit, arch, kernel, docker string }

// inspectHost reads the revision of the repository and the Docker engine. It
// refuses local changes, because a record names the commit that ran.
func inspectHost() (*host, error) {
	changes, err := output("git", "status", "--porcelain", "--", ".", ":(exclude,glob)*/*/"+experiment.RecordsName)
	if err != nil {
		return nil, err
	}
	if changes != "" {
		return nil, errors.New("-record needs a commit without local changes")
	}
	commit, err := output("git", "rev-parse", "HEAD")
	if err != nil {
		return nil, err
	}
	info, err := output("docker", "info", "-f", "{{.Architecture}} {{.KernelVersion}} {{.ServerVersion}}")
	if err != nil {
		return nil, err
	}
	fields := strings.Fields(info)
	if len(fields) != 3 {
		return nil, fmt.Errorf("docker info: unexpected %q", info)
	}
	return &host{commit, fields[0], fields[1], fields[2]}, nil
}

func output(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).Output()
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) {
		err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(exit.Stderr)))
	}
	if err != nil {
		return "", fmt.Errorf("%s %s: %w", name, args[0], err)
	}
	return strings.TrimSpace(string(out)), nil
}

// record appends the record of a run to the ones of its experiment below dir.
func (h *host) record(dir string, j job, start time.Time, took time.Duration, findings []experiment.Finding, observations []experiment.Observation) error {
	digests, err := output("docker", "image", "inspect", "-f", "{{range .RepoDigests}}{{println .}}{{end}}", j.image)
	if err != nil {
		return err
	}
	// The findings repeat the image that the record already names.
	stripped := make([]experiment.Finding, len(findings))
	for i, f := range findings {
		f.Image = ""
		stripped[i] = f
	}
	return addRecord(dir, j.ID, experiment.Record{
		Time: start.UTC().Format(time.RFC3339), Version: j.version, Image: j.image, Digest: digest(digests, j.image),
		Commit: h.commit, Arch: h.arch, Kernel: h.kernel, Docker: h.docker, Seconds: int(took.Round(time.Second).Seconds()),
		Findings: stripped, Observations: observations,
	})
}

// addRecord adds the record to the ones of the experiment below root.
func addRecord(root, id string, r experiment.Record) error {
	path := recordsPath(root, id)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return r.Append(path)
}

func recordsPath(root, id string) string {
	return filepath.Join(root, filepath.FromSlash(id), experiment.RecordsName)
}

// digest returns the digest that image has in its own repository, given the
// lines of its RepoDigests.
func digest(lines, image string) string {
	repository, _, _ := strings.Cut(image, "@")
	if i := strings.LastIndex(repository, ":"); i > strings.LastIndex(repository, "/") {
		repository = repository[:i]
	}
	for line := range strings.Lines(lines) {
		if name, digest, ok := strings.Cut(strings.TrimSpace(line), "@"); ok && name == repository {
			return digest
		}
	}
	return ""
}

// report prints what was recorded for each selected version of a defect or an
// observation, and for versions that only the records know.
func report(w io.Writer, root string, cases []experiment.Case, filter experiment.Filter) error {
	headers := map[experiment.Kind]string{
		experiment.KindDefect:      "| Defect | Tracker | Version | Status | Recorded | Runs | Last run |\n| --- | --- | --- | --- | --- | --- | --- |",
		experiment.KindObservation: "| Observation | Tracker | Version | Recorded | Runs | Last run |\n| --- | --- | --- | --- | --- | --- |",
	}
	var out []string
	var last experiment.Kind
	for _, c := range byKind(cases) {
		records, err := experiment.LoadRecords(recordsPath(root, c.ID))
		if err != nil {
			return err
		}
		selected := c.Rows(filter)
		if filter.Status == "" {
			selected = append(selected, unlisted(c, filter, records)...)
		}
		if len(selected) > 0 && c.Kind() != last {
			if last != "" {
				out = append(out, "")
			}
			last = c.Kind()
			out = append(out, headers[last])
		}
		for _, r := range selected {
			status := ""
			if r.Kind == experiment.KindDefect {
				status = string(r.Status) + " | "
			}
			results, runs, date := summarize(r, records)
			out = append(out, fmt.Sprintf("| `%s` | %s | %s | %s%s | %d | %s |", r.Name(), trackers(r.Refs), r.Version, status, results, runs, date))
		}
	}
	if len(out) == 0 {
		return errors.New("nothing matches")
	}
	_, err := fmt.Fprintln(w, strings.Join(out, "\n"))
	return err
}

// unknown is the status of a version that a defect does not list.
const unknown experiment.Status = "unknown"

// unlisted returns rows for recorded versions that the manifest does not list for
// a selected defect or observation.
func unlisted(c experiment.Case, filter experiment.Filter, records []experiment.Record) []experiment.Row {
	version := filter.Version
	filter.Version = ""
	seen := map[[2]string]bool{}
	known := map[string]experiment.Row{}
	var defects []string
	for _, r := range c.Rows(filter) {
		seen[[2]string{r.Defect, r.Version}] = true
		if _, ok := known[r.Defect]; !ok {
			defects = append(defects, r.Defect)
			known[r.Defect] = r
		}
	}
	var rows []experiment.Row
	for _, defect := range defects {
		for _, record := range records {
			key := [2]string{defect, record.Version}
			if record.Version == "" || seen[key] || version != "" && record.Version != version {
				continue
			}
			seen[key] = true
			row := known[defect]
			row.Version = record.Version
			if row.Kind == experiment.KindDefect {
				row.Status = unknown
			}
			if _, runs, _ := summarize(row, records); runs > 0 {
				rows = append(rows, row)
			}
		}
	}
	return rows
}

// summarize returns the distinct outcomes that were recorded for the row, the
// number of runs that decided it and the date and architecture of the last.
func summarize(row experiment.Row, records []experiment.Record) (results string, runs int, last string) {
	var outcomes []string
	add := func(outcome string) {
		if !slices.Contains(outcomes, outcome) {
			outcomes = append(outcomes, outcome)
		}
	}
	for _, r := range records {
		if r.Version != row.Version {
			continue
		}
		decided := false
		for _, f := range r.Findings {
			if f.Defect == row.Defect {
				decided = true
				add(strings.TrimSpace(f.Variant + " " + string(f.Result)))
			}
		}
		if row.Kind == experiment.KindObservation {
			decided = true
			for _, line := range lines(r.Observations) {
				add(line)
			}
		}
		if decided {
			runs++
			last = strings.Split(r.Time, "T")[0] + " " + r.Arch
		}
	}
	if runs == 0 {
		return "none", 0, ""
	}
	return strings.Join(outcomes, "<br>"), runs, last
}
