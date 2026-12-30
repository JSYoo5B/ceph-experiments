package config_target_whitespace_not_trimmed_test

import (
	"fmt"
	"slices"
)

const (
	target = "osd.0"
	// spaced is the same target with two spaces behind it.
	spaced = target + "  "
	option = "debug_ms"
	// The value that the test sets, and the one that the OSD has without it.
	value        = "1/1"
	defaultValue = "0/0"
)

// entry is an option in the configuration database.
type entry struct {
	Section string `json:"section"`
	Name    string `json:"name"`
	Value   string `json:"value"`
}

// sections returns the targets that have the option.
func sections(database []entry) []string {
	var found []string
	for _, e := range database {
		if e.Name == option {
			found = append(found, e.Section)
		}
	}
	return found
}

// observation has the value of the option in the OSD after the command with the spaces, and
// the targets that had the option in the database after it and after the removal.
type observation struct {
	Value      string
	Set, Unset []string
}

// judge returns the symptoms that the option is stored for another target, which the OSD
// does not read and the removal does not find. Without them the option must reach the OSD,
// and the removal must delete it.
func judge(o observation) ([]string, error) {
	switch {
	case o.Value == defaultValue && slices.Equal(o.Set, []string{spaced}) && slices.Equal(o.Unset, []string{spaced}):
		return []string{
			fmt.Sprintf("the option is stored for %q, and %s does not get it", spaced, target),
			"the removal for " + target + " does not delete it",
		}, nil
	case o.Value == value && slices.Equal(o.Set, []string{target}) && len(o.Unset) == 0:
		return nil, nil
	}
	return nil, fmt.Errorf("neither another target nor the right one: %+v", o)
}
