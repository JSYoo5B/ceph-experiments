package dot_subvolume_name_marks_parent_directory_test

import (
	"fmt"
	"slices"
)

// exitInvalid is the exit status for EINVAL.
const exitInvalid = 22

// observation has the exit status of the command with a bad name, whether the MDS takes
// the directory to which the name leads for a subvolume, and the exit status of the create
// of a subvolume below it.
type observation struct {
	Command int
	Marked  bool
	Create  int
}

// judge returns the symptoms that every bad name marks the directory, and that
// no subvolume can be created below it any more. Without them every name must be refused,
// and nothing may change.
func judge(names map[string]observation) ([]string, error) {
	var symptoms []string
	for name, o := range names {
		switch {
		case o.Marked && o.Create == exitInvalid:
			symptoms = append(symptoms, fmt.Sprintf("the name %q makes a subvolume of a parent directory, and no other can be created below it", name))
		case o != observation{exitInvalid, false, 0}:
			return nil, fmt.Errorf("the name %q neither marks the directory nor is refused: %+v", name, o)
		}
	}
	if len(names) == 0 || len(symptoms) != 0 && len(symptoms) != len(names) {
		return nil, fmt.Errorf("%d of %d names have the symptom: %q", len(symptoms), len(names), symptoms)
	}
	slices.Sort(symptoms)
	return symptoms, nil
}
