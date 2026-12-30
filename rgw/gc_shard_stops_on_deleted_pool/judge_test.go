package gc_shard_stops_on_deleted_pool_test

import "fmt"

// state has the number of entries of garbage collection and of RADOS objects in
// the pool that is not deleted.
type state struct{ Entries, Objects int }

// judge returns the symptom that garbage collection left the entries and the
// data as they were. before is the state before it ran, which must have an entry
// for each pool. Without the symptom nothing must be left.
func judge(before, after state) ([]string, error) {
	switch {
	case before.Entries != 2 || before.Objects == 0:
		return nil, fmt.Errorf("condition not established: garbage collection has other work than one object of each pool: %+v", before)
	case after == before:
		return []string{"garbage collection never removed the data after the entry of the deleted pool"}, nil
	case after != state{}:
		return nil, fmt.Errorf("garbage collection neither stopped nor finished: %+v, then %+v", before, after)
	}
	return nil, nil
}
