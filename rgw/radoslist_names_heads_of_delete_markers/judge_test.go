package radoslist_names_heads_of_delete_markers_test

import (
	"fmt"
	"slices"
)

// difference has the names that are only in the list or only in the pool.
type difference struct {
	OnlyListed, OnlyStored []string
}

func (d difference) none() bool {
	return len(d.OnlyListed)+len(d.OnlyStored) == 0
}

// diff compares the names in the list with those in the pool.
func diff(listed, stored []string) difference {
	var d difference
	for _, name := range listed {
		if !slices.Contains(stored, name) {
			d.OnlyListed = append(d.OnlyListed, name)
		}
	}
	for _, name := range stored {
		if !slices.Contains(listed, name) {
			d.OnlyStored = append(d.OnlyStored, name)
		}
	}
	return d
}

// judge returns the symptom that the list has the name of a head object for the delete
// marker, which does not exist. A list without another name is a different problem.
func judge(d difference, head string) ([]string, error) {
	switch {
	case d.none():
		return nil, nil
	case len(d.OnlyStored) == 0 && slices.Equal(d.OnlyListed, []string{head}):
		return []string{"the list has a RADOS object for a delete marker"}, nil
	}
	return nil, fmt.Errorf("the list and the pool: %+v", d)
}
