package lc_dm_expiration_page_boundary_test

import (
	"fmt"
	"net/http"
	"slices"
)

// page is the number of entries that lifecycle lists at once.
const page = 1000

// entry is a version or a delete marker in the listing of the bucket.
type entry struct {
	Key    string
	Marker bool
}

// answer is the answer to a read of a key.
type answer struct {
	Status      int
	Error, Data string
}

// observation has the number of shards of the bucket index, the listing before and after the lifecycle pass and the answers for
// both deleted keys after it.
type observation struct {
	Shards         int
	Before, After  []entry
	Middle, Target answer
}

// tail returns the last entries, those that are not fillers.
func tail(entries []entry) []entry { return entries[max(0, len(entries)-6):] }

// judge returns the symptom that the deleted data of "target" is back.
func judge(o observation) ([]string, error) {
	deleted, alone := answer{Status: http.StatusNotFound, Error: "NoSuchKey"}, entry{"z-alone", true}
	switch {
	case o.Shards != 1:
		return nil, fmt.Errorf("condition not established: the bucket index has %d shards", o.Shards)
	case len(o.Before) != page+2 || o.Before[page-1] != entry{"target", true} || o.Before[page] != entry{"target", false} || o.Before[page+1] != alone:
		return nil, fmt.Errorf("condition not established: %d entries that end with %v", len(o.Before), tail(o.Before))
	case slices.Contains(o.After, alone):
		return nil, fmt.Errorf("control not established: the pass kept the marker without other versions")
	case o.Middle != deleted || !slices.Contains(o.After, entry{"middle", true}):
		return nil, fmt.Errorf("control not established: the deleted key within the page: %+v", o.Middle)
	}
	kept := slices.Contains(o.After, entry{"target", true})
	switch {
	case !kept && o.Target == answer{Status: http.StatusOK, Data: data}:
		return []string{"lifecycle removes a delete marker at the end of a page, and the deleted object is back"}, nil
	case !kept || o.Target != deleted:
		return nil, fmt.Errorf("the deleted key at the end of the page: %+v, marker kept: %t", o.Target, kept)
	}
	return nil, nil
}
