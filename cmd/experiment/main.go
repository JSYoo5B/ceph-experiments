// Command experiment finds experiments by service, tracker number, version and
// status, and runs them on Ceph versions, comparing what each run printed with
// what its experiment.json says about the version. Run it from the repository
// root.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
)

const usage = `usage:
  go run ./cmd/experiment list [-q] [filters] [NAME...]
  go run ./cmd/experiment run [-n] [-record] [-only NAME] [filters] [-image IMAGE] [NAME...]
  go run ./cmd/experiment report [filters] [NAME...]

NAME is an experiment as <service>/<case>. The filters narrow the selection:
  -service cephfs|mgr|mon|rbd|rgw
  -tracker NUMBER                          a Ceph tracker number
  -version VERSION                         a Ceph version, such as 20.2.6
  -status before|affected|fixed|observe

list prints the known versions of each defect, or with -q only the names of
the experiments.

run needs a filter or a name. It runs each selected experiment on its selected
versions. With -version it also runs experiments that do not know the version
yet and prints their results without judging them, unless -status is given.
-image runs any image in place of the versions, without judging it. -n prints
the experiments and images without running them. -only NAME keeps one of the
selected experiments, for running each on its own machine.

-record appends every run that passed to the results.jsonl of its experiment,
also when its result is not the required one. It needs a commit without local
changes. report prints the recorded results of each defect and version.
`

func main() {
	if err := execute(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "experiment:", err)
		os.Exit(1)
	}
}

func execute(args []string) error {
	if len(args) == 0 || !slices.Contains([]string{"list", "run", "report"}, args[0]) {
		return errors.New(usage)
	}
	var filter experiment.Filter
	var image, only string
	var quiet, dry, record bool
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	flags.StringVar(&filter.Service, "service", "", "")
	flags.IntVar(&filter.Tracker, "tracker", 0, "")
	flags.StringVar(&filter.Version, "version", "", "")
	flags.StringVar((*string)(&filter.Status), "status", "", "")
	switch args[0] {
	case "run":
		flags.StringVar(&image, "image", "", "")
		flags.BoolVar(&dry, "n", false, "")
		flags.StringVar(&only, "only", "", "")
		flags.BoolVar(&record, "record", false, "")
	case "list":
		flags.BoolVar(&quiet, "q", false, "")
	}
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	filter.Names = flags.Args()
	filter.Version = strings.TrimPrefix(filter.Version, "v")

	cases, err := experiment.Open(".")
	if err != nil {
		return err
	}
	for _, name := range filter.Names {
		if !slices.ContainsFunc(cases, func(c experiment.Case) bool { return c.ID == name }) {
			return fmt.Errorf("no experiment %q", name)
		}
	}
	switch args[0] {
	case "list":
		return list(os.Stdout, cases, filter, quiet)
	case "report":
		return report(os.Stdout, ".", cases, filter)
	}
	if filter.Service == "" && filter.Tracker == 0 && filter.Version == "" && filter.Status == "" && len(filter.Names) == 0 {
		return errors.New(usage)
	}
	if image != "" && (filter.Version != "" || filter.Status != "") {
		return errors.New("-image replaces -version and -status")
	}
	jobs := plan(cases, filter, image)
	if only != "" {
		jobs = slices.DeleteFunc(jobs, func(j job) bool { return j.ID != only })
	}
	if len(jobs) == 0 {
		return errors.New("nothing matches")
	}
	if dry {
		for _, j := range jobs {
			fmt.Println(j.ID, j.image)
		}
		return nil
	}
	if !record {
		return run(jobs, nil)
	}
	host, err := inspectHost()
	if err != nil {
		return err
	}
	return run(jobs, host)
}

// list prints one line for each defect with the selected versions by status.
func list(w io.Writer, cases []experiment.Case, filter experiment.Filter, quiet bool) error {
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	found := false
	for _, c := range cases {
		rows := c.Rows(filter)
		found = found || len(rows) > 0
		if quiet {
			if len(rows) > 0 {
				fmt.Fprintln(table, c.ID)
			}
			continue
		}
		for len(rows) > 0 {
			first := rows[0]
			n := slices.IndexFunc(rows, func(r experiment.Row) bool { return r.Defect != first.Defect })
			if n < 0 {
				n = len(rows)
			}
			fmt.Fprintf(table, "%s\t%s\t%s\n", first.Name(), trackers(first.Refs), versions(rows[:n]))
			rows = rows[n:]
		}
	}
	if !found {
		return errors.New("nothing matches")
	}
	return table.Flush()
}

func trackers(refs []experiment.Ref) string {
	if len(refs) == 0 {
		return "-"
	}
	var numbers []string
	for _, ref := range refs {
		numbers = append(numbers, fmt.Sprint(ref.Tracker))
	}
	return strings.Join(numbers, ",")
}

func versions(rows []experiment.Row) string {
	var groups []string
	for _, status := range []experiment.Status{experiment.Before, experiment.Affected, experiment.Fixed, experiment.Observed} {
		var of []string
		for _, r := range rows {
			if r.Status == status {
				of = append(of, r.Version)
			}
		}
		if len(of) > 0 {
			groups = append(groups, string(status)+" "+strings.Join(of, " "))
		}
	}
	return strings.Join(groups, "; ")
}

// job is one experiment on one image. Version is empty for a given image.
type job struct {
	experiment.Case
	version, image string
}

// judged reports whether the manifest says anything about the job's version.
func (j job) judged() bool {
	return j.version != "" && len(j.Rows(experiment.Filter{Version: j.version})) > 0
}

// plan returns the runs that the filter selects. A version that an experiment
// does not know is run for it as well, unless a status is wanted.
func plan(cases []experiment.Case, filter experiment.Filter, image string) []job {
	var jobs []job
	for _, c := range cases {
		if image != "" {
			if len(c.Rows(filter)) > 0 {
				jobs = append(jobs, job{c, "", image})
			}
			continue
		}
		var selected []string
		for _, r := range c.Rows(filter) {
			selected = append(selected, r.Version)
		}
		if len(selected) == 0 && filter.Version != "" && filter.Status == "" {
			any := filter
			any.Version = ""
			if len(c.Rows(any)) > 0 {
				selected = append(selected, filter.Version)
			}
		}
		slices.SortFunc(selected, experiment.CompareVersions)
		for _, version := range slices.Compact(selected) {
			jobs = append(jobs, job{c, version, experiment.OfficialImage(version)})
		}
	}
	return jobs
}

// run runs the jobs one after another and records them if host is given.
func run(jobs []job, host *host) error {
	rows := []string{"| Experiment | Image | Results | Verdict | Time |", "| --- | --- | --- | --- | --- |"}
	failed := 0
	for _, j := range jobs {
		fmt.Printf("== %s on %s\n", j.ID, j.image)
		start := time.Now()
		log, testErr := goTest(j)
		took := time.Since(start)
		findings, reasons := judge(j, log, testErr)
		if host != nil && passed(log, testErr) {
			if err := host.record(j, start, took, findings, log); err != nil {
				reasons = append(reasons, "not recorded: "+err.Error())
			}
		}
		if len(reasons) > 0 {
			failed++
		}
		rows = append(rows, row(j, findings, reasons, took))
	}
	fmt.Printf("\n%s\n", strings.Join(rows, "\n"))
	if failed > 0 {
		return fmt.Errorf("%d of %d runs did not give the required result", failed, len(jobs))
	}
	return nil
}

// goTest runs the experiment's package on the job's image, streams its output
// and returns it.
func goTest(j job) (string, error) {
	var log bytes.Buffer
	cmd := exec.Command("go", "test", "-count=1", "-v", "-timeout", j.Timeout, "./"+j.ID)
	cmd.Env = append(os.Environ(), experiment.ImageEnv+"="+j.image)
	cmd.Stdout = io.MultiWriter(os.Stdout, &log)
	cmd.Stderr = cmd.Stdout
	err := cmd.Run()
	return log.String(), err
}

// passed reports whether every condition of the run held.
func passed(log string, testErr error) bool {
	return testErr == nil && !strings.Contains(log, "--- SKIP:")
}

// judge returns the findings of one run and why it is not the required
// outcome. A failed or skipped test never counts, whatever it printed: its
// conditions did not all hold.
func judge(j job, log string, testErr error) ([]experiment.Finding, []string) {
	var reasons []string
	if testErr != nil {
		reasons = append(reasons, "go test: "+testErr.Error())
	}
	if strings.Contains(log, "--- SKIP:") {
		reasons = append(reasons, "a test was skipped")
	}
	findings, err := experiment.ParseFindings(log)
	if err != nil {
		reasons = append(reasons, err.Error())
	}
	return findings, append(reasons, j.Check(j.version, findings)...)
}

func row(j job, findings []experiment.Finding, reasons []string, took time.Duration) string {
	var got []string
	for _, f := range findings {
		name := strings.Trim(f.Defect+"/"+f.Variant, "/")
		if name != "" {
			name = "`" + name + "` "
		}
		got = append(got, name+string(f.Result))
	}
	verdict := "as required"
	switch {
	case len(reasons) > 0:
		verdict = strings.Join(reasons, "; ")
	case !j.judged():
		verdict = "not judged"
	}
	return fmt.Sprintf("| `%s` | `%s` | %s | %s | %s |", j.ID, j.image, strings.Join(got, "<br>"), verdict, took.Round(time.Second))
}
