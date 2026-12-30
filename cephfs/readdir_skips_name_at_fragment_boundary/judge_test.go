package readdir_skips_name_at_fragment_boundary_test

import (
	"fmt"
	"slices"
)

// listing has the names in a directory and in its snapshot.
type listing struct {
	Snapshot []string `json:"snapshot"`
	Live     []string `json:"live"`
}

// fragment is a part of a directory in the MDS. It has the names whose hash starts with
// the first Bits bits of Value.
type fragment struct {
	Value uint32 `json:"value"`
	Bits  int    `json:"bits"`
}

// startsAt reports whether a fragment other than the whole directory starts at the hash.
func startsAt(fragments []fragment, hash uint32) bool {
	return slices.ContainsFunc(fragments, func(f fragment) bool { return f.Bits > 0 && f.Value == hash })
}

// sameNames reports whether got has each of the names once and no other.
func sameNames(got, names []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(names)))
}

// judge returns the symptom that both listings lack only the name at the boundary.
// Without it both must have all names. others are the names without this one.
func judge(l listing, boundary string, others []string) ([]string, error) {
	all := append([]string{boundary}, others...)
	switch {
	case sameNames(l.Snapshot, others) && sameNames(l.Live, others):
		return []string{"a listing without an error lacks the name at the start of a fragment"}, nil
	case sameNames(l.Snapshot, all) && sameNames(l.Live, all):
		return nil, nil
	}
	return nil, fmt.Errorf("the listings neither have all names nor lack only %s: %+v", boundary, l)
}
