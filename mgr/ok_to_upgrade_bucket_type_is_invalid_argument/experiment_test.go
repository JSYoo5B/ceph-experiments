package ok_to_upgrade_bucket_type_is_invalid_argument

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestCheck checks the upgrade of the OSDs in a datacenter.
func TestCheck(t *testing.T) {
	// Given a datacenter in the CRUSH map. As the controls, the check gives a report for a host
	// with the same version, and says that an unknown bucket does not exist.
	lab := harness.Start(t)
	version := readVersion(lab)
	lab.Exec("ceph", "osd", "crush", "add-bucket", "tc-dc", "datacenter")
	if got := check(lab, readHost(lab), version); !got.isReport() {
		t.Fatalf("control not established: no report for a host: %+v", got)
	}
	if got := check(lab, "tc-none", version); !got.isMissing() {
		t.Fatalf("control not established: an unknown bucket is not reported as missing: %+v", got)
	}

	// When the bucket is the datacenter, whose type the check does not support.
	got := check(lab, "tc-dc", version)

	// Then the check refuses the type with a code of its own. The defect is reproduced if this
	// is the code of an invalid argument, which a mistake in the command has too.
	switch {
	case !got.refusesType():
		t.Fatalf("the check did not refuse the type: %+v", got)
	case got.Code == einval:
		lab.Reproduced("an unsupported bucket type has the code of an invalid argument")
	default:
		lab.NotReproduced()
	}
}
