package free_score_reports_missing_wal_device

import (
	"regexp"
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// makeStore makes the store of an OSD in files and returns its directory.
func makeStore(lab *harness.Lab, options ...string) string {
	lab.T.Helper()
	path := lab.Exec("mktemp", "-d")
	lab.Exec(append([]string{"ceph-osd", "--mkfs", "--no-mon-config", "-i", "90",
		"--fsid", lab.Exec("ceph", "fsid"), "--osd-uuid", lab.Exec("uuidgen"), "--osd-data", path, "--osd-objectstore", "bluestore",
		"--bluestore-block-size", "1073741824", "--bluestore-block-db-size", "268435456", "--bluestore-block-wal-size", "134217728"}, options...)...)
	return path
}

// report has the devices for which a command of the tool printed an answer, and those for
// which it printed a failure.
type report struct {
	Exit             int
	Answered, Failed []string
}

func runTool(lab *harness.Lab, command, path string) report {
	lab.T.Helper()
	errors := path + "." + command + ".err"
	// The log goes to the same output by default and can split a line of the tool.
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Client, "sh", "-c", `exec ceph-bluestore-tool "$1" --path "$2" --err-to-stderr=false 2>"$3"`, "sh", command, path, errors)
	if err != nil {
		lab.T.Fatal(err)
	}
	r := parseReport(code, string(out), lab.Exec("cat", errors))
	lab.T.Logf("%s: %+v", command, r)
	return r
}

var (
	answer  = regexp.MustCompile(`(?m)^(block|bluefs-db|bluefs-wal):$`)
	failure = regexp.MustCompile(`(?m)^failure querying '([^']*)'$`)
)

// parseReport reads the two outputs of the tool.
func parseReport(exit int, stdout, stderr string) report {
	return report{exit, names(answer, stdout), names(failure, stderr)}
}

func names(line *regexp.Regexp, output string) []string {
	var found []string
	for _, match := range line.FindAllStringSubmatch(output, -1) {
		found = append(found, match[1])
	}
	slices.Sort(found)
	return found
}

// has tells whether the command succeeded with answers and failures for exactly these
// devices.
func (r report) has(answered, failed []string) bool {
	return r.Exit == 0 && slices.Equal(r.Answered, answered) && slices.Equal(r.Failed, failed)
}

func requireAnswers(t *testing.T, r report, devices []string) {
	t.Helper()
	if !r.has(devices, nil) {
		t.Fatalf("control not established: the tool does not only answer for %q: %+v", devices, r)
	}
}
