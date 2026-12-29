package multisite_suspended_versioning_delete_not_synced_test

import (
	"fmt"
	"slices"
)

// version is a version or a delete marker of the object. Null tells whether it has the
// ID "null".
type version struct {
	Marker, Null bool
}

// observation has what both zones list for the bucket with suspended versioning after
// the delete, and what they list for the other one. Readable tells whether the second
// zone returns the data of the version "null".
type observation struct {
	First, Second, Never []version
	Readable             bool
}

// judge returns the symptom that the second zone keeps the object below a marker with
// an ID of its own.
func judge(o observation) ([]string, error) {
	deleted := []version{{Marker: true, Null: true}}
	kept := []version{{Marker: true}, {Null: true}}
	switch {
	case !slices.Equal(o.First, deleted):
		return nil, fmt.Errorf("control not established: the first zone lists %+v", o.First)
	case len(o.Never) > 0:
		return nil, fmt.Errorf("control not established: the bucket without versioning has %+v", o.Never)
	case slices.Equal(o.Second, kept) && o.Readable:
		return []string{"the second zone keeps an object that was deleted while versioning is suspended"}, nil
	case !slices.Equal(o.Second, deleted) || o.Readable:
		return nil, fmt.Errorf("the second zone lists %+v, data readable: %t", o.Second, o.Readable)
	}
	return nil, nil
}
