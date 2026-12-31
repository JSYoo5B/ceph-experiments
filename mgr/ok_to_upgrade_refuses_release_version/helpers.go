package ok_to_upgrade_refuses_release_version

import (
	"strings"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// readVersion returns the short version of osd.0. The error text of the check names this field
// as the source of a valid version.
func readVersion(lab *harness.Lab) string {
	lab.T.Helper()
	version := harness.Decode[struct {
		Short string `json:"ceph_version_short"`
	}](lab.T, lab.Exec("ceph", "osd", "metadata", "0", "--format", "json")).Short
	if version == "" {
		lab.T.Fatal("osd.0 has no short version")
	}
	lab.T.Logf("osd.0 has the version %s", version)
	return version
}

// answer is the result of a check.
type answer int

const (
	otherAnswer answer = iota
	// report is an answer about the OSDs. It can say that an upgrade is not safe now.
	report
	// badFormat is the refusal of the version.
	badFormat
)

// classify returns the kind of the answer. Only the report has the name of the object.
func classify(code int, out string) answer {
	switch {
	case strings.Contains(out, `"ok_to_upgrade"`):
		return report
	case code == einval && strings.Contains(out, "Invalid Ceph version (short) format"):
		return badFormat
	}
	return otherAnswer
}

// einval is the exit code of the ceph command for an invalid argument.
const einval = 22

// check asks whether osd.0 can be upgraded to version.
func check(lab *harness.Lab, version string) answer {
	lab.T.Helper()
	args := []string{"timeout", "60", "ceph", "osd", "ok-to-upgrade", "osd.0", version}
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Client, args...)
	if err != nil {
		lab.T.Fatalf("%q: %v", args, err)
	}
	lab.T.Logf("%q: exit code %d: %s", args, code, out)
	return classify(code, string(out))
}
