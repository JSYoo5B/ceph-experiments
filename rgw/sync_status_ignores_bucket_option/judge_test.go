package sync_status_ignores_bucket_option_test

import (
	"fmt"
	"strings"
)

// answer is the exit status and the output of a command.
type answer struct {
	Exit   int
	Output string
}

// aboutZone reports whether the answer is the state of the replication of a zone.
func (a answer) aboutZone() bool {
	return a.Exit == 0 && strings.Contains(a.Output, "metadata sync") && strings.Contains(a.Output, "data sync source")
}

// judge returns the symptom that the command ignores the bucket.
func judge(a answer) ([]string, error) {
	switch {
	case a.aboutZone():
		return []string{"the state of the zone is the answer for a missing bucket"}, nil
	case a.Exit != 0 && strings.Contains(a.Output, "bucket sync status"):
		return nil, nil
	}
	return nil, fmt.Errorf("sync status with a bucket: %+v", a)
}
