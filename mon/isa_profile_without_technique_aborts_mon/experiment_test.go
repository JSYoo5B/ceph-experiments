package isa_profile_without_technique_aborts_mon

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestCreateProfile creates a profile for the ISA plugin with the number of data chunks only.
func TestCreateProfile(t *testing.T) {
	// Given three monitors with a default profile for another plugin. As the controls, they
	// accept a short profile while the default one is for the ISA plugin, and a profile with
	// all values after the change.
	lab := harness.Start(t)
	requireSucceeded(t, createProfile(lab, "tc-default", "k=4"))
	setDefaultProfile(lab, "plugin=jerasure technique=reed_sol_van k=2 m=2")
	requireSucceeded(t, createProfile(lab, "tc-full", "k=4", "m=2", "technique=reed_sol_van"))

	// When another profile has neither a technique nor a number of coding chunks.
	got := createProfile(lab, "tc-short", "k=4")

	// Then the monitors use defaults or refuse the profile for the missing values. The defect is
	// reproduced if the plugin reads values that the profile does not have, and so gets other
	// content of the memory. Either the leader aborts, and the command gets no answer because the
	// client also sends it to the next leader. Or the monitor refuses this content as a wrong
	// technique, although the profile names none.
	switch aborted := countAborted(readMonitors(lab)); {
	case aborted > 0 && !got.Answered:
		lab.Reproduced("monitors aborted and the command got no answer")
	case aborted == 0 && got.WrongTechnique:
		lab.Reproduced("the monitor refused a technique that the profile does not name")
	case aborted == 0 && got.Answered:
		lab.NotReproduced()
	default:
		t.Fatalf("%d monitors aborted, but the command has the result %+v", aborted, got)
	}
}
