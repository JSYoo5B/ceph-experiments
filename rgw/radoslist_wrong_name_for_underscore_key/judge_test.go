package radoslist_wrong_name_for_underscore_key_test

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

// judge returns the symptom that the head object of the key _key is not in the list of the
// bucket with this ID. Its name has one more underscore than the key, and the wrong name has
// two more. Quincy does not print the wrong one, because it leaves out heads that it does not
// find.
func judge(d difference, id string) ([]string, error) {
	head, wrong := id+"___key", id+"____key"
	switch {
	case d.none():
		return nil, nil
	case slices.Equal(d.OnlyStored, []string{head}) && (len(d.OnlyListed) == 0 || slices.Equal(d.OnlyListed, []string{wrong})):
		return []string{"the list does not have the head object of a versioned key with an underscore"}, nil
	}
	return nil, fmt.Errorf("the list and the pool: %+v", d)
}
