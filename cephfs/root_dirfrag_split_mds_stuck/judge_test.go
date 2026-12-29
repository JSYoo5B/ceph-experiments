package root_dirfrag_split_mds_stuck_test

import "fmt"

// state is the filesystem after a restart of its MDS.
type state struct {
	// Rank is the state of rank 0 in the MDS map, or "none" if no MDS holds it.
	Rank string
	// Files reports whether all files have their data.
	Files bool
}

var healthy = state{Rank: "up:active", Files: true}

// judge returns the symptom that rank 0 does not come back after the split of the
// root. fragments is the number of fragments that the root had before the
// restart, which is one if the MDS refused the split.
func judge(fragments int, s state) ([]string, error) {
	switch {
	case fragments == 2 && s.Rank != healthy.Rank:
		return []string{"the MDS does not become active after the split of the root directory"}, nil
	case fragments < 1 || fragments > 2 || s != healthy:
		return nil, fmt.Errorf("the root had %d fragments, and after the restart: %+v", fragments, s)
	}
	return nil, nil
}
