package root_dirfrag_split_mds_stuck

import (
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type restartCase struct {
	// split is the directory that is split into fragments before the restart, if any.
	split string
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestRestart restarts the MDS of a filesystem.
func TestRestart(t *testing.T) {
	for name, c := range map[string]restartCase{
		"without a split": {
			split:                "",
			reproducesOnAffected: false,
		},
		"after a split of a directory below the root": {
			split:                "/dir",
			reproducesOnAffected: false,
		},
		"after a split of the root": {
			split:                "/",
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testRestart(t, c) })
	}
}

func testRestart(t *testing.T, c restartCase) {
	// Given ten files in the root and in /dir, and an MDS that does not merge such small
	// fragments again.
	lab := harness.Start(t)
	lab.Exec("ceph", "config", "set", "mds", "mds_bal_merge_size", "0")
	makeFiles(lab, 10, "/", "/dir")
	requireFiles(lab, 10, "/", "/dir")

	// When the MDS restarts, also after it has split a directory. Its answer is the same
	// whether it splits the directory or not, and it goes on with the split after that.
	fragments := 1
	if c.split != "" {
		rank := "mds." + lab.FS.FilesystemName + ":0"
		lab.Exec("ceph", "tell", rank, "dirfrag", "split", c.split, "0/0", "1")
		time.Sleep(10 * time.Second)
		fragments = countFragments(lab, c.split)
		lab.Exec("ceph", "tell", rank, "flush", "journal")
	}
	got := restartMDS(lab, 3*time.Minute)

	// Then the MDS becomes active, and all files have their data. The defect is reproduced
	// if it does not find the root, because the split has removed the object of the only
	// fragment that it looks for. A corrected MDS refuses to split the root.
	if !c.reproducesOnAffected {
		if c.split != "" {
			requireSplit(t, fragments)
		}
		requireActive(t, got)
		requireFiles(lab, 10, "/", "/dir")
		return
	}
	switch {
	case fragments == 2 && got == restarted{Rank: "damaged", RootMissing: true}:
		lab.Reproduced("the MDS does not find the root directory after its split and marks its rank as damaged")
	case (fragments == 1 || fragments == 2) && got == restarted{Rank: "up:active"}:
		requireFiles(lab, 10, "/", "/dir")
		lab.NotReproduced()
	default:
		t.Fatalf("the root had %d fragments, and after the restart the MDS is neither active nor without its root: %+v", fragments, got)
	}
}
