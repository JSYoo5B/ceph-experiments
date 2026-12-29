package bi_list_unicode_loop_test

import "fmt"

// listing is what "bi list" printed: all entries and how many of them differ.
// Ended reports whether the command came to its end.
type listing struct {
	Entries  int  `json:"entries"`
	Distinct int  `json:"distinct"`
	Ended    bool `json:"ended"`
}

// complete reports whether the listing ended with at least three entries for
// each object, each printed once.
func (l listing) complete() bool {
	return l.Ended && l.Entries == l.Distinct && l.Distinct >= 3*objects
}

// result is the listing of a bucket and the exit code of its resharding.
type result struct {
	Listing listing
	Reshard int
}

// timedOut is the exit code of the timeout command.
const timedOut = 124

// judge returns the symptoms that the listing starts over and that the resharding
// does not end. control is the bucket with ASCII names. Without the symptoms the
// other bucket must have the same result.
func judge(control, got result) ([]string, error) {
	repeats := !got.Listing.Ended && got.Listing.Entries >= limit && got.Listing.Distinct <= control.Listing.Distinct
	switch {
	case !control.Listing.complete() || control.Reshard != 0:
		return nil, fmt.Errorf("control not established: the bucket with ASCII names: %+v", control)
	case repeats && got.Reshard == timedOut:
		return []string{"the listing of the bucket index repeats its entries without end", "the resharding does not end"}, nil
	case got != control:
		return nil, fmt.Errorf("the bucket with non-ASCII names has another result: %+v, want %+v", got, control)
	}
	return nil, nil
}
