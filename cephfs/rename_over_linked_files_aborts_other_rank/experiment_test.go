package rename_over_linked_files_aborts_other_rank

import (
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type renameCase struct {
	// journal is "sync" if the client waits until the first rename is in the journal of rank 1.
	// With "pause" it is not there before the second rename begins, because rank 1 writes no
	// journal for five seconds.
	journal string
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestRenames renames two files over the two names of a third one.
func TestRenames(t *testing.T) {
	for name, c := range map[string]renameCase{
		"second after the journal":  {journal: "sync", reproducesOnAffected: false},
		"second before the journal": {journal: "pause", reproducesOnAffected: true},
	} {
		t.Run(name, func(t *testing.T) { testRenames(t, c) })
	}
}

func testRenames(t *testing.T, c renameCase) {
	// Given two active MDSs and a standby. Rank 1 has the directories with both names of the
	// file "f". Rank 0 has the file "u", so it takes part in the second rename.
	lab := harness.Start(t)
	if err := lab.FS.ScaleMDS(lab.Ctx, 2, 1); err != nil {
		t.Fatal(err)
	}
	makeFiles(lab)

	// When "t" is renamed over the first name and "u" over the second one. A rename returns
	// before it is in the journal.
	got := renameFiles(lab, c.journal)
	if !slices.Contains(got.Early, "first") {
		t.Fatalf("condition not established: the first rename did not return within five seconds")
	}
	aborts := waitAborts(lab)

	// Then both renames succeed, and the second one waits until the first is in the journal.
	// The defect is reproduced if rank 0 aborts, because it got the old file of the first name.
	switch {
	case len(aborts) == 0:
		requireRenamed(lab, got)
		if waited := !slices.Contains(got.Early, "second"); waited != (c.journal == "pause") {
			t.Fatalf("condition not established: the second rename waited for the pause: %t", waited)
		}
		if c.reproducesOnAffected {
			lab.NotReproduced()
		}
	case c.reproducesOnAffected && slices.Equal(aborts, []string{linkAssertion}):
		lab.Reproduced("the MDS of the other rank aborts when the first rename completes")
	default:
		t.Fatalf("an MDS aborted: %q", aborts)
	}
}
