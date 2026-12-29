package admin_object_put_versioned_overwrite_test

import (
	"fmt"
	"slices"
)

// uploads is the data of the uploads of a key in their order.
var uploads = []string{"first data", "second data", "third data"}

// observation has the data of all versions from the newest to the oldest, for the key
// with three uploads with S3 and for the one whose last two were done with radosgw-admin.
type observation struct {
	S3, Admin []string
}

// judge returns the symptom that the second upload of the key is lost.
func judge(o observation) ([]string, error) {
	all, lost := []string{uploads[2], uploads[1], uploads[0]}, []string{uploads[2], uploads[0]}
	switch {
	case !slices.Equal(o.S3, all):
		return nil, fmt.Errorf("control not established: %q", o.S3)
	case slices.Equal(o.Admin, lost):
		return []string{"radosgw-admin object put replaces the current version in a versioned bucket"}, nil
	case !slices.Equal(o.Admin, all):
		return nil, fmt.Errorf("the versions after radosgw-admin object put: %q", o.Admin)
	}
	return nil, nil
}
