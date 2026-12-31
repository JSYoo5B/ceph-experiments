package sts_assume_missing_role_by_admin_crashes

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type callerCase struct {
	// admin tells whether the user that calls AssumeRole has the admin flag.
	admin bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestAssumeMissingRole calls AssumeRole for a role that does not exist.
func TestAssumeMissingRole(t *testing.T) {
	for name, c := range map[string]callerCase{
		"as an ordinary user": {
			admin:                false,
			reproducesOnAffected: false,
		},
		"as an administrator": {
			admin:                true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testAssumeMissingRole(t, c) })
	}
}

func testAssumeMissingRole(t *testing.T, c callerCase) {
	// Given a gateway with the STS API, an ordinary user, and an administrator that can
	// assume the role "tc-role".
	lab := harness.Start(t)
	administrator := createAdmin(lab)
	createRole(lab, administrator, "tc-role")
	requireAssumed(t, assumeRole(lab, administrator, "tc-role"))

	// When one of them assumes a role that does not exist.
	caller := lab.S3
	if c.admin {
		caller = administrator
	}
	got := assumeRole(lab, caller, "tc-missing")
	state := readGateway(lab, got)
	next := assumeRole(lab, administrator, "tc-role")

	// Then the gateway answers that there is no such role and still serves the existing one.
	// The defect is reproduced if the request ends it with a segmentation fault.
	if !c.reproducesOnAffected {
		requireRefused(t, got, state, next)
		return
	}
	switch {
	case got.Lost && next.Lost && state.segfaulted():
		lab.Reproduced("the gateway crashed with a segmentation fault and the request got no answer")
	case got == noSuchRole && next == assumed && state.healthy():
		lab.NotReproduced()
	default:
		t.Fatalf("the request neither crashed the gateway nor was refused for its role: %+v, %+v, next request %+v", got, state, next)
	}
}
