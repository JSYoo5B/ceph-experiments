package admin_object_put_versioned_overwrite_test

import (
	"fmt"
	"slices"
)

// uploads is the data of the uploads of a key in their order.
var uploads = []string{"first data", "second data", "third data"}

// version is a version of a key. Null tells whether it has the ID "null".
type version struct {
	Data string
	Null bool
}

// observation has all versions from the newest to the oldest, for the key with three
// uploads with S3 and for the one whose last two were done with radosgw-admin. Stored has
// those of the latter before its last upload.
type observation struct {
	S3, Stored, Admin []version
}

// judge returns the symptom that the second upload of the key is lost.
func judge(o observation) ([]string, error) {
	all := []version{{Data: uploads[2]}, {Data: uploads[1]}, {Data: uploads[0]}}
	// The version null of the second upload, and then of the third.
	second, lost := []version{{uploads[1], true}, all[2]}, []version{{uploads[2], true}, all[2]}
	switch {
	case !slices.Equal(o.S3, all):
		return nil, fmt.Errorf("control not established: %+v", o.S3)
	case !slices.Equal(o.Stored, second) && !slices.Equal(o.Stored, all[1:]):
		return nil, fmt.Errorf("condition not established: the versions after the second upload: %+v", o.Stored)
	case slices.Equal(o.Stored, second) && slices.Equal(o.Admin, lost):
		return []string{"radosgw-admin object put replaces the current version in a versioned bucket"}, nil
	case !slices.Equal(o.Stored, all[1:]) || !slices.Equal(o.Admin, all):
		return nil, fmt.Errorf("the versions after radosgw-admin object put: %+v, then %+v", o.Stored, o.Admin)
	}
	return nil, nil
}
