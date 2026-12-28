// Command experiment lists the experiments and runs one on the Ceph versions
// of its versions.json, comparing what each run printed with what that version
// must give. Run it from the repository root.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
)

const usage = `usage:
  go run ./cmd/experiment list
  go run ./cmd/experiment run [-role before|affected|fixed|observe] [-image IMAGE] NAME

run without flags runs every version of the experiment. -role keeps the
versions of one role. -image runs one image that needs no manifest entry and
prints its results without judging them.
`

func main() {
	if err := execute(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "experiment:", err)
		os.Exit(1)
	}
}

func execute(args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	switch args[0] {
	case "list":
		return list(os.Stdout)
	case "run":
		flags := flag.NewFlagSet("run", flag.ContinueOnError)
		flags.Usage = func() { fmt.Fprint(os.Stderr, usage) }
		role := flags.String("role", "", "")
		image := flags.String("image", "", "")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 1 || *role != "" && *image != "" {
			return errors.New(usage)
		}
		return run(flags.Arg(0), experiment.Role(*role), *image)
	default:
		return errors.New(usage)
	}
}

func list(w io.Writer) error {
	paths, err := filepath.Glob("*/*/versions.json")
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		return errors.New("no experiments here; run from the repository root")
	}
	for _, manifest := range paths {
		m, err := experiment.Load(manifest)
		if err != nil {
			return err
		}
		fmt.Fprintln(w, filepath.ToSlash(filepath.Dir(manifest)))
		for _, r := range m.Runs {
			fmt.Fprintf(w, "  %-9s %s\n", r.Role, r.Image)
		}
		for _, role := range slices.Sorted(maps.Keys(m.Unavailable)) {
			fmt.Fprintf(w, "  %-9s none: %s\n", role, m.Unavailable[role])
		}
	}
	return nil
}

func run(name string, role experiment.Role, image string) error {
	if !filepath.IsLocal(name) || path.Clean(name) != name || strings.Count(name, "/") != 1 {
		return fmt.Errorf("invalid experiment name %q, want <service>/<case>", name)
	}
	m, err := experiment.Load(filepath.Join(name, "versions.json"))
	if err != nil {
		return err
	}
	runs := m.Runs
	switch {
	case image != "":
		runs = []experiment.Run{{Image: image}}
	case role != "":
		runs = slices.DeleteFunc(slices.Clone(runs), func(r experiment.Run) bool { return r.Role != role })
		if len(runs) == 0 {
			return fmt.Errorf("%s has no %s version", name, role)
		}
	}
	rows := []string{"| Role | Image | Results | Verdict | Time |", "| --- | --- | --- | --- | --- |"}
	failed := 0
	for _, r := range runs {
		fmt.Printf("== %s %s on %s\n", name, r.Role, r.Image)
		start := time.Now()
		log, testErr := goTest(name, r.Image, m.Timeout)
		results, reasons := judge(r, log, testErr)
		if len(reasons) > 0 {
			failed++
		}
		rows = append(rows, row(r, results, reasons, time.Since(start)))
	}
	fmt.Printf("\n%s\n", strings.Join(rows, "\n"))
	if failed > 0 {
		return fmt.Errorf("%d of %d runs did not give the required result", failed, len(runs))
	}
	return nil
}

// goTest runs the experiment's package on image, streams its output and
// returns it.
func goTest(name, image, timeout string) (string, error) {
	var log bytes.Buffer
	cmd := exec.Command("go", "test", "-count=1", "-v", "-timeout", timeout, "./"+name)
	cmd.Env = append(os.Environ(), experiment.ImageEnv+"="+image)
	cmd.Stdout = io.MultiWriter(os.Stdout, &log)
	cmd.Stderr = cmd.Stdout
	err := cmd.Run()
	return log.String(), err
}

// judge returns the results of one run and why it is not the required
// outcome. A failed or skipped test never counts, whatever it printed: its
// conditions did not all hold.
func judge(r experiment.Run, log string, testErr error) (map[string]experiment.Result, []string) {
	var reasons []string
	if testErr != nil {
		reasons = append(reasons, "go test: "+testErr.Error())
	}
	if strings.Contains(log, "--- SKIP:") {
		reasons = append(reasons, "a test was skipped")
	}
	results, err := experiment.ParseResults(log)
	if err != nil {
		reasons = append(reasons, err.Error())
	}
	return results, append(reasons, r.Check(results)...)
}

func row(r experiment.Run, results map[string]experiment.Result, reasons []string, took time.Duration) string {
	var got []string
	for _, name := range slices.Sorted(maps.Keys(results)) {
		got = append(got, fmt.Sprintf("`%s` %s", name, results[name]))
	}
	verdict := "as required"
	switch {
	case len(reasons) > 0:
		verdict = strings.Join(reasons, "; ")
	case r.Role == "":
		verdict = "not judged"
	}
	return fmt.Sprintf("| %s | `%s` | %s | %s | %s |", r.Role, r.Image, strings.Join(got, "<br>"), verdict, took.Round(time.Second))
}
