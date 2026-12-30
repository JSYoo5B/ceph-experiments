package encrypted_fast_diff_offsets_test

import (
	"fmt"
	"slices"
)

const mib = 1 << 20

// extent is an offset and a length.
type extent [2]int64

// image has the size that a client sees, and the extents with data that a diff
// reports without and with whole_object. FastDiff tells whether the image has the feature
// and its object map was valid after the diff. Without that a diff takes another path, which
// reports the right whole objects on every version.
type image struct {
	Size           int64
	Parts, Objects []extent
	FastDiff       bool `json:"fast_diff"`
}

type observation struct {
	Plain, Encrypted image
}

// judge returns the symptom that the objects of the encrypted image are reported
// behind their place by the size of the header.
func judge(o observation) ([]string, error) {
	written := []extent{{0, 4096}, {20 * mib, 4096}}
	objects := []extent{{0, 4 * mib}, {20 * mib, 4 * mib}}
	header := o.Plain.Size - o.Encrypted.Size
	// The object with the header, and the two that are behind the data by its size.
	shifted := []extent{{0, 4 * mib}, {header, 4 * mib}, {20*mib + header, 4 * mib}}
	switch {
	case !o.Plain.FastDiff || !o.Encrypted.FastDiff:
		return nil, fmt.Errorf("condition not established: an image has no valid fast diff: %+v", o)
	case !slices.Equal(o.Plain.Parts, written) || !slices.Equal(o.Plain.Objects, objects) || !slices.Equal(o.Encrypted.Parts, written):
		return nil, fmt.Errorf("control not established: %+v", o)
	case header < 4*mib:
		return nil, fmt.Errorf("condition not established: the header of the encrypted image has %d bytes", header)
	case slices.Equal(o.Encrypted.Objects, shifted):
		return []string{"a fast diff of an encrypted image reports shifted offsets"}, nil
	case !slices.Equal(o.Encrypted.Objects, objects):
		return nil, fmt.Errorf("the encrypted image has the objects %v", o.Encrypted.Objects)
	}
	return nil, nil
}
