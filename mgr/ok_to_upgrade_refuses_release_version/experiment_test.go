package ok_to_upgrade_refuses_release_version

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestCheck checks the upgrade of an OSD to the version of a release.
func TestCheck(t *testing.T) {
	// Given a cluster of a release. As the controls, the check gives a report for the version
	// of a development build, and refuses a text that is no version.
	lab := harness.Start(t)
	version := readVersion(lab)
	if got := check(lab, version+"-1-gabcdef0"); got != report {
		t.Fatalf("control not established: no report for the version of a development build: %d", got)
	}
	if got := check(lab, "tc-none"); got != badFormat {
		t.Fatalf("control not established: a text that is no version is not refused: %d", got)
	}

	// When the version is the one that the OSD itself reports.
	got := check(lab, version)

	// Then the check gives a report. The defect is reproduced if it refuses the format, because
	// it wants the suffix of a development build.
	switch got {
	case badFormat:
		lab.Reproduced("the upgrade check refuses the version of a release")
	case report:
		lab.NotReproduced()
	default:
		t.Fatal("the check gave neither a report nor a refusal of the format")
	}
}
