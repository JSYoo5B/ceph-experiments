package legacy_replication_destination_test

import "fmt"

const (
	destination = "tc-replication-destination"
	prefix      = "arn:aws:s3:::"
	arn         = prefix + destination
)

// judgeDestinations judges the destinations that the reader returns for the
// policy that it stored itself, which is the control, and for the legacy one.
func judgeDestinations(fresh, legacy string) ([]string, error) {
	if fresh != arn {
		return nil, fmt.Errorf("fresh destination %q, want %q", fresh, arn)
	}
	switch legacy {
	case arn:
		return nil, nil
	case prefix + arn:
		return []string{"doubled legacy destination ARN prefix"}, nil
	default:
		return nil, fmt.Errorf("unexpected legacy destination %q", legacy)
	}
}
