package ok_to_upgrade_bucket_type_is_invalid_argument

import (
	"strings"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// These are exit codes of the ceph command.
const (
	enoent = 2
	einval = 22
)

// readVersion returns the short version of osd.0 with the suffix of a development build. The
// check refuses a version without it.
func readVersion(lab *harness.Lab) string {
	lab.T.Helper()
	version := harness.Decode[struct {
		Short string `json:"ceph_version_short"`
	}](lab.T, lab.Exec("ceph", "osd", "metadata", "0", "--format", "json")).Short
	if version == "" {
		lab.T.Fatal("osd.0 has no short version")
	}
	return version + "-1-gabcdef0"
}

// readHost returns the name of the host bucket with osd.0.
func readHost(lab *harness.Lab) string {
	lab.T.Helper()
	host := harness.Decode[struct {
		Location map[string]string `json:"crush_location"`
	}](lab.T, lab.Exec("ceph", "osd", "find", "0", "--format", "json")).Location["host"]
	if host == "" {
		lab.T.Fatal("osd.0 has no host in the CRUSH map")
	}
	return host
}

// answer is the result of a check.
type answer struct {
	Code int
	Out  string
}

// isReport tells whether the answer is about the OSDs. It can say that an upgrade is not safe
// now.
func (a answer) isReport() bool { return strings.Contains(a.Out, `"ok_to_upgrade"`) }

// refusesType tells whether the answer is about the type of the bucket.
func (a answer) refusesType() bool {
	return a.Code != 0 && strings.Contains(a.Out, "is incompatible for upgradability check")
}

// isMissing tells whether the answer is that the bucket does not exist.
func (a answer) isMissing() bool {
	return a.Code == enoent && strings.Contains(a.Out, "does not exist")
}

// check asks whether the OSDs in the bucket can be upgraded to version.
func check(lab *harness.Lab, bucket, version string) answer {
	lab.T.Helper()
	args := []string{"timeout", "60", "ceph", "osd", "ok-to-upgrade", bucket, version}
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Client, args...)
	if err != nil {
		lab.T.Fatalf("%q: %v", args, err)
	}
	lab.T.Logf("%q: exit code %d: %s", args, code, out)
	return answer{code, string(out)}
}
