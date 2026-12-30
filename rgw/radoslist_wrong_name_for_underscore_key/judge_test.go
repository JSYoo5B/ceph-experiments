package radoslist_wrong_name_for_underscore_key_test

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

// judge returns the symptom that the head object is not in the list. Quincy does not print
// the wrong name, because it leaves out heads that it does not find.
func judge(d difference) ([]string, error) {
	switch {
	case d == difference{}:
		return nil, nil
	case d.OnlyStored == 1 && d.OnlyListed <= 1:
		return []string{"the list does not have the head object of a versioned key with an underscore"}, nil
	}
	return nil, fmt.Errorf("the list and the pool: %+v", d)
}
