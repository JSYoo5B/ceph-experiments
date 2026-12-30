package group_snap_list_over_64_test

import "fmt"

// chunk is the number of snapshots that an OSD reads at once.
const chunk = 64

func count(names []string) map[string]int {
	n := map[string]int{}
	for _, name := range names {
		n[name]++
	}
	return n
}

// complete reports whether the list has each of the first n snapshots once.
func complete(names []string, n int) bool {
	counts := count(names)
	for i := range n {
		if counts[snapshot(i)] != 1 {
			return false
		}
	}
	return len(names) == n
}

// judge returns the symptom that the list of 65 snapshots has more entries than
// names. full is the list of the first 64.
func judge(full, more []string) ([]string, error) {
	switch {
	case !complete(full, chunk):
		return nil, fmt.Errorf("control not established: the list of %d snapshots has %d entries with %d names", chunk, len(full), len(count(full)))
	case len(more) > chunk+1 && len(count(more)) <= chunk+1:
		return []string{"the list of 65 group snapshots repeats entries"}, nil
	case !complete(more, chunk+1):
		return nil, fmt.Errorf("the list of %d snapshots has %d entries with %d names", chunk+1, len(more), len(count(more)))
	}
	return nil, nil
}
