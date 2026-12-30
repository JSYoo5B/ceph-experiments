package free_score_reports_missing_wal_device_test

import (
	"fmt"
	"regexp"
	"slices"
)

// The names that the tool has for the devices of a store.
const (
	block = "block"
	db    = "bluefs-db"
	wal   = "bluefs-wal"
)

// observation has the devices for which a command printed an answer, and those for which it
// printed a failure.
type observation struct {
	Exit             int
	Answered, Failed []string
}

var (
	answer = regexp.MustCompile(`(?m)^(block|bluefs-db|bluefs-wal):$`)
	// The log of the tool goes to the same output and can share a line with it.
	failure = regexp.MustCompile(`failure querying '([^']*)'`)
)

// parse reads the two outputs of the tool.
func parse(exit int, stdout, stderr string) observation {
	return observation{exit, names(answer, stdout), names(failure, stderr)}
}

func names(line *regexp.Regexp, output string) []string {
	var found []string
	for _, match := range line.FindAllStringSubmatch(output, -1) {
		found = append(found, match[1])
	}
	slices.Sort(found)
	return found
}

// answersOnly reports whether the command answered for exactly these devices, without a
// failure.
func (o observation) answersOnly(devices ...string) bool {
	return o.Exit == 0 && len(o.Failed) == 0 && slices.Equal(o.Answered, devices)
}

// store is a store with the devices that it has, and what the commands printed for it.
type store struct {
	Devices, Missing []string
	Commands         map[string]observation
}

// judge returns the symptoms that all commands fail for each device that a store does not
// have. Without them the commands must answer for its devices only.
func judge(stores []store) ([]string, error) {
	var symptoms []string
	asked := 0
	for _, s := range stores {
		for command, o := range s.Commands {
			asked++
			switch {
			case o.answersOnly(s.Devices...):
			case o.Exit == 0 && slices.Equal(o.Answered, s.Devices) && slices.Equal(o.Failed, s.Missing):
				symptoms = append(symptoms, fmt.Sprintf("%s for a store with %q reports a failure for %q", command, s.Devices, s.Missing))
			default:
				return nil, fmt.Errorf("%s for a store with %q: %+v", command, s.Devices, o)
			}
		}
	}
	if asked == 0 || len(symptoms) != 0 && len(symptoms) != asked {
		return nil, fmt.Errorf("%d of %d commands have the symptom: %q", len(symptoms), asked, symptoms)
	}
	slices.Sort(symptoms)
	return symptoms, nil
}
