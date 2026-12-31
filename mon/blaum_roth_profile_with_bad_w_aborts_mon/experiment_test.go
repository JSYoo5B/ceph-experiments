package blaum_roth_profile_with_bad_w_aborts_mon

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestCreateProfile creates a profile with a word size that is not a number.
func TestCreateProfile(t *testing.T) {
	// Given three monitors. As the control, they accept a profile with a valid word size.
	lab := harness.Start(t)
	requireSucceeded(t, createProfile(lab, "tc-valid", "6"))

	// When the word size of another profile is a letter.
	got := createProfile(lab, "tc-bad", "x")

	// Then the monitors answer, with or without an error. The defect is reproduced if the
	// leader aborts, because it converts the letter to a number. The command then gets no
	// answer, because the client also sends it to the next leader.
	switch aborted := countAborted(readMonitors(lab)); {
	case aborted > 0 && !got.Answered:
		lab.Reproduced("monitors aborted and the command got no answer")
	case aborted == 0 && got.Answered:
		lab.NotReproduced()
	default:
		t.Fatalf("%d monitors aborted, but the command has the result %+v", aborted, got)
	}
}
