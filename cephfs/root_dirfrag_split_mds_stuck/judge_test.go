package root_dirfrag_split_mds_stuck_test

import "fmt"

// state is the filesystem after a restart of its MDS.
type state struct {
	// Rank is the state of rank 0 in the MDS map, "damaged" if the map has it as
	// such, or "none" if no MDS holds it.
	Rank string
	// Missing reports whether an MDS found no RADOS object for the root as one
	// fragment.
	Missing bool
	// Files reports whether all files have their data.
	Files bool
}

const (
	damaged = "damaged"
	// missingRoot is the start of the error in the log of the MDS. 0x1 is the root.
	missingRoot = "dir 0x1 object missing on disk"
)

var healthy = state{Rank: "up:active", Files: true}

// judge returns the symptom that rank 0 is damaged after the split of the root,
// because the MDS does not find the root. fragments is the number of fragments that the root had before the
// restart, which is one if the MDS refused the split.
func judge(fragments int, s state) ([]string, error) {
	switch {
	case fragments == 2 && s == state{Rank: damaged, Missing: true}:
		return []string{"the MDS does not find the root directory after its split and marks its rank as damaged"}, nil
	case fragments < 1 || fragments > 2 || s != healthy:
		return nil, fmt.Errorf("the root had %d fragments, and after the restart: %+v", fragments, s)
	}
	return nil, nil
}
