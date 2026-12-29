package encrypted_fast_diff_offsets_test

import (
	"fmt"
	"slices"
)

const mib = 1 << 20

// extent is an offset and a length.
type extent [2]int64

// image has the size that a client sees, and the extents with data that a diff
// reports without and with whole_object.
type image struct {
	Size           int64
	Parts, Objects []extent
}

type observation struct {
	Plain, Encrypted image
}

// covers reports whether one of the extents has the offset.
func covers(extents []extent, offset int64) bool {
	return slices.ContainsFunc(extents, func(e extent) bool { return e[0] <= offset && offset < e[0]+e[1] })
}

// judge returns the symptom that the objects of the encrypted image are reported
// behind their place by the size of the header.
func judge(o observation) ([]string, error) {
	written := []extent{{0, 4096}, {20 * mib, 4096}}
	objects := []extent{{0, 4 * mib}, {20 * mib, 4 * mib}}
	header := o.Plain.Size - o.Encrypted.Size
	got := o.Encrypted.Objects
	switch {
	case !slices.Equal(o.Plain.Parts, written) || !slices.Equal(o.Plain.Objects, objects) || !slices.Equal(o.Encrypted.Parts, written):
		return nil, fmt.Errorf("control not established: %+v", o)
	case header < 4*mib:
		return nil, fmt.Errorf("condition not established: the header of the encrypted image has %d bytes", header)
	case !covers(got, 20*mib) && covers(got, 20*mib+header):
		return []string{"a fast diff of an encrypted image reports shifted offsets"}, nil
	case !slices.Equal(got, objects):
		return nil, fmt.Errorf("the encrypted image has the objects %v", got)
	}
	return nil, nil
}
