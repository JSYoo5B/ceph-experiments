// Command experiment finds experiments by kind, service, tracker number,
// version and status, and runs them on Ceph versions. It compares the results
// for a defect with what experiment.json says about the version, and an
// observation with the recorded ones. Run it from the repository root.
package main

import (
	"bytes"
	"cmp"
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
  ./experiment list [-q] [filters] [NAME...]
  ./experiment run [-n] [-record DIR] [-only NAMES] [filters] [-image IMAGE] [NAME...]
  ./experiment report [filters] [NAME...]
  ./experiment import DIR
  ./experiment index

NAME is an experiment as <service>/<case>. The filters narrow the selection:
  -kind defect|observation
  -service cephfs|mgr|mon|osd|rbd|rgw
  -tracker NUMBER                          a Ceph tracker number
  -version VERSION                         a Ceph version, such as 20.2.6
  -status before|affected|fixed            what the version is to a defect

list prints the known versions of each defect and observation, or with -q only
the names of the experiments. With -version it also prints where experiment.json
does not list the version: its recorded results or, without any, the closest
listed or recorded versions of the same release series. These are hints and not a status.
-status then selects by the closest versions, and -q leaves them out.

run needs a filter, a name, -since or -pending. It runs each selected
experiment on its selected versions. With -version it also runs experiments
that do not know the version yet and prints their results without judging
them, unless -status is given. An observation is compared with the last record
of the same version or, without one, of the closest earlier version. A
difference does not fail the run. -image runs any image in place of the
versions, without judging it.
  -since COMMIT   only experiments whose code differs from the one at COMMIT, and
                  versions that experiment.json did not list there
  -pending        only versions without a record of the present code
  -only NAMES     only these of the selected experiments, separated by commas
  -n              print the experiments and images without running them
The code of an experiment is everything in its directory except README.md,
experiment.json and results.jsonl.

-record writes a record of every run that passed below DIR, also when its
result is not the required one. It needs a commit without local changes. import
adds the records below DIR to the results.jsonl of the experiments. report
prints what was recorded for each defect, observation and version. index prints
INDEX.md. The Experiment workflow records its runs with these commands.
`

func main() {
	if err := execute(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "experiment:", err)
		os.Exit(1)
	}
}

func execute(args []string) error {
	if len(args) == 0 || !slices.Contains([]string{"list", "run", "report", "import", "index"}, args[0]) {
		return errors.New(usage)
	}
	var filter experiment.Filter
	var image, only, since, record string
	var quiet, dry, pending bool
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	flags.StringVar((*string)(&filter.Kind), "kind", "", "")
	flags.StringVar(&filter.Service, "service", "", "")
	flags.IntVar(&filter.Tracker, "tracker", 0, "")
	flags.StringVar(&filter.Version, "version", "", "")
	flags.StringVar((*string)(&filter.Status), "status", "", "")
	switch args[0] {
	case "run":
		flags.StringVar(&image, "image", "", "")
		flags.BoolVar(&dry, "n", false, "")
		flags.StringVar(&only, "only", "", "")
		flags.StringVar(&since, "since", "", "")
		flags.BoolVar(&pending, "pending", false, "")
		flags.StringVar(&record, "record", "", "")
	case "list":
		flags.BoolVar(&quiet, "q", false, "")
	}
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	var dirs []string
	if args[0] == "import" {
		dirs = flags.Args()
	} else {
		filter.Names = flags.Args()
	}
	filter.Version = strings.TrimPrefix(filter.Version, "v")
	if filter.Kind != "" && !slices.Contains(experiment.Kinds, filter.Kind) {
		return fmt.Errorf("unknown kind %q", filter.Kind)
	}
	if filter.Status != "" && !slices.Contains(experiment.Statuses, filter.Status) {
		return fmt.Errorf("unknown status %q", filter.Status)
	}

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
		return list(os.Stdout, ".", cases, filter, quiet)
	case "report":
		return report(os.Stdout, ".", cases, filter)
	case "import":
		if flags.NFlag() > 0 || len(dirs) != 1 {
			return errors.New("import takes one directory")
		}
		return importRecords(os.Stdout, ".", dirs[0], cases)
	case "index":
		if flags.NFlag() > 0 || flags.NArg() > 0 {
			return errors.New("index takes no arguments")
		}
		return index(os.Stdout, ".", cases, gitHistory())
	}
	if filter.Kind == "" && filter.Service == "" && filter.Tracker == 0 && filter.Version == "" && filter.Status == "" && len(filter.Names) == 0 && since == "" && !pending {
		return errors.New(usage)
	}
	if image != "" && (filter.Version != "" || filter.Status != "" || pending) {
		return errors.New("-image replaces -version, -status and -pending")
	}
	jobs := plan(cases, filter, image)
	if only != "" {
		names := strings.Split(only, ",")
		jobs = slices.DeleteFunc(jobs, func(j job) bool { return !slices.Contains(names, j.ID) })
	}
	if len(jobs) == 0 {
		return errors.New("nothing matches")
	}
	if jobs, err = due(jobs, ".", gitHistory(), since, pending); err != nil {
		return err
	}
	if len(jobs) == 0 {
		fmt.Fprintln(os.Stderr, "nothing to run")
		return nil
	}
	if dry {
		for _, j := range jobs {
			fmt.Println(j.ID, j.image)
		}
		return nil
	}
	if record == "" {
		return run(jobs, nil, "")
	}
	host, err := inspectHost()
	if err != nil {
		return err
	}
	return run(jobs, host, record)
}

// list prints one line for each defect with the selected versions by status,
// and then one for each observation with its selected versions. For a selected
// version it adds what is known where experiment.json does not list it.
func list(w io.Writer, root string, cases []experiment.Case, filter experiment.Filter, quiet bool) error {
	if quiet {
		found := false
		for _, c := range cases {
			if len(c.Rows(filter)) > 0 {
				found = true
				fmt.Fprintln(w, c.ID)
			}
		}
		if !found {
			return errors.New("nothing matches")
		}
		return nil
	}
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	var last experiment.Kind
	for _, c := range byKind(cases) {
		rows := c.Rows(filter)
		if len(rows) > 0 && c.Kind() != last {
			if last != "" {
				fmt.Fprintln(table)
			}
			last = c.Kind()
			fmt.Fprintf(table, "%s\tTRACKER\tVERSIONS\n", strings.ToUpper(string(last)))
		}
		for _, rows := range byDefect(rows) {
			fmt.Fprintf(table, "%s\t%s\t%s\n", rows[0].Name(), trackers(rows[0].Refs), versions(rows))
		}
	}
	if last != "" && filter.Version != "" {
		fmt.Fprintln(table)
	}
	if err := table.Flush(); err != nil {
		return err
	}
	found := last != ""
	if filter.Version != "" {
		more, err := listClosest(w, root, cases, filter)
		if err != nil {
			return err
		}
		found = found || more
	}
	if !found {
		return errors.New("nothing matches")
	}
	return nil
}

// byKind returns the experiments that decide defects before the observations.
func byKind(cases []experiment.Case) []experiment.Case {
	return slices.SortedStableFunc(slices.Values(cases), func(a, b experiment.Case) int {
		return cmp.Compare(slices.Index(experiment.Kinds, a.Kind()), slices.Index(experiment.Kinds, b.Kind()))
	})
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
	for _, status := range append(slices.Clone(experiment.Statuses), "") {
		var of []string
		for _, r := range rows {
			if r.Status == status {
				of = append(of, r.Version)
			}
		}
		if len(of) > 0 {
			groups = append(groups, strings.TrimSpace(string(status)+" "+strings.Join(of, " ")))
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

// due returns the jobs whose code has changed since the commit or whose version
// was not listed there, unless the commit is empty, and with pending only those
// without a record of the present code.
func due(jobs []job, root string, h *history, since string, pending bool) ([]job, error) {
	var left []job
	for _, j := range jobs {
		if since != "" {
			changed, err := h.changed(since, j.ID)
			if err != nil {
				return nil, err
			}
			if !changed {
				if listed, err := h.listed(since, j.ID, j.version); err != nil {
					return nil, err
				} else if listed {
					continue
				}
			}
		}
		if pending {
			records, err := experiment.LoadRecords(recordsPath(root, j.ID))
			if err != nil {
				return nil, err
			}
			if h.current(records, j.ID, j.version) != nil {
				continue
			}
		}
		left = append(left, j)
	}
	return left, nil
}

// run runs the jobs one after another and, if host is given, writes their
// records below dir.
func run(jobs []job, host *host, dir string) error {
	rows := []string{"| Experiment | Image | Results | Verdict | Time |", "| --- | --- | --- | --- | --- |"}
	failed := 0
	for _, j := range jobs {
		fmt.Printf("== %s on %s\n", j.ID, j.image)
		start := time.Now()
		log, testErr := goTest(j)
		took := time.Since(start)
		findings, observations, reasons := judge(j, log, testErr)
		records, err := experiment.LoadRecords(recordsPath(".", j.ID))
		if err != nil {
			reasons = append(reasons, err.Error())
		}
		if host != nil && passed(log, testErr) {
			if err := host.record(dir, j, start, took, findings, observations); err != nil {
				reasons = append(reasons, "not recorded: "+err.Error())
			}
		}
		if len(reasons) > 0 {
			failed++
		}
		rows = append(rows, row(j, results(findings, observations), verdict(j, observations, records, reasons), took))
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

// passed reports whether every condition of the run held and its results can be
// read. Cases that contradict each other leave no result.
func passed(log string, testErr error) bool {
	_, findingsErr := experiment.ParseFindings(log)
	_, observationsErr := experiment.ParseObservations(log)
	return testErr == nil && !strings.Contains(log, "--- SKIP:") && findingsErr == nil && observationsErr == nil
}

// judge returns what one run printed and why it is not the required outcome. A
// failed or skipped test never counts, whatever it printed: its conditions did
// not all hold.
func judge(j job, log string, testErr error) ([]experiment.Finding, []experiment.Observation, []string) {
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
	observations, err := experiment.ParseObservations(log)
	if err != nil {
		reasons = append(reasons, err.Error())
	}
	if j.Kind() == experiment.KindObservation && len(reasons) == 0 && len(observations) == 0 {
		reasons = append(reasons, "no observation")
	}
	return findings, observations, append(reasons, j.Check(j.version, findings)...)
}

// verdict says how the run compares with what is known. Records are those from
// before the run.
func verdict(j job, observations []experiment.Observation, records []experiment.Record, reasons []string) string {
	switch {
	case len(reasons) > 0:
		return strings.Join(reasons, "; ")
	case j.Kind() == experiment.KindObservation:
		return compare(j.version, observations, records)
	case !j.judged():
		return "not judged"
	}
	return "as required"
}

// compare says how the observations differ from the last record of the version
// or, without one, of the closest earlier version. An image without a version
// has nothing to compare with.
func compare(version string, observations []experiment.Observation, records []experiment.Record) string {
	var base *experiment.Record
	for i, r := range records {
		if version == "" || r.Version == "" || experiment.CompareVersions(r.Version, version) > 0 {
			continue
		}
		if base == nil || experiment.CompareVersions(r.Version, base.Version) >= 0 {
			base = &records[i]
		}
	}
	if base == nil {
		return "nothing to compare with"
	}
	before, now := lines(base.Observations), lines(observations)
	var changes []string
	for _, line := range before {
		if !slices.Contains(now, line) {
			changes = append(changes, "was "+line)
		}
	}
	for _, line := range now {
		if !slices.Contains(before, line) {
			changes = append(changes, "now "+line)
		}
	}
	if len(changes) == 0 {
		return "same as " + base.Version
	}
	return "differs from " + base.Version + ": " + strings.Join(changes, "; ")
}

func lines(observations []experiment.Observation) []string {
	var lines []string
	for _, o := range observations {
		lines = append(lines, o.Name+": "+o.Value)
	}
	return lines
}

func results(findings []experiment.Finding, observations []experiment.Observation) string {
	var got []string
	for _, f := range findings {
		name := strings.Trim(f.Defect+"/"+f.Variant, "/")
		if name != "" {
			name = "`" + name + "` "
		}
		got = append(got, name+string(f.Result))
	}
	return strings.Join(append(got, lines(observations)...), "<br>")
}

func row(j job, results, verdict string, took time.Duration) string {
	return fmt.Sprintf("| `%s` | `%s` | %s | %s | %s |", j.ID, j.image, results, verdict, took.Round(time.Second))
}
