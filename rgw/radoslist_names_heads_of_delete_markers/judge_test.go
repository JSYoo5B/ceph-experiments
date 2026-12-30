package radoslist_names_heads_of_delete_markers_test

import (
	"fmt"
	"slices"
)

// difference counts the names that are only in the list or only in the pool.
type difference struct {
	OnlyListed, OnlyStored int
}

// diff compares the names in the list with those in the pool.
func diff(listed, stored []string) difference {
	var d difference
	for _, name := range listed {
		if !slices.Contains(stored, name) {
			d.OnlyListed++
		}
	}
	for _, name := range stored {
		if !slices.Contains(listed, name) {
			d.OnlyStored++
		}
	}
	return d
}

// judge returns the symptom that the list has the name of an object that does not exist.
func judge(d difference) ([]string, error) {
	switch d {
	case difference{}:
		return nil, nil
	case difference{OnlyListed: 1}:
		return []string{"the list has a RADOS object for a delete marker"}, nil
	}
	return nil, fmt.Errorf("the list and the pool: %+v", d)
}
