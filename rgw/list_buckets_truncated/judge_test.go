package list_buckets_truncated_test

import (
	"fmt"
	"slices"
)

// judge returns the symptom that the list ends after the first chunk of the
// buckets. Without it the list must have all of them.
func judge(buckets, listed []string) ([]string, error) {
	switch {
	case slices.Equal(listed, buckets[:chunk]):
		return []string{fmt.Sprintf("ListBuckets returned %d of %d buckets", chunk, len(buckets))}, nil
	case !slices.Equal(listed, buckets):
		return nil, fmt.Errorf("the list has neither the first chunk nor all buckets: %v", listed)
	}
	return nil, nil
}
