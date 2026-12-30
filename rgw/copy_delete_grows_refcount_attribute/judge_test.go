package copy_delete_grows_refcount_attribute_test

import "fmt"

const copies = 500

// observation has the size of the attribute after one copy and after many more. It is -1 if
// the tail object has no attribute.
type observation struct {
	First, Last int
}

// judge returns the symptom that the attribute grows with each copy. A reference is the tag
// of a request, which has more than 16 bytes. All versions keep a reference for the object
// itself, so an absent attribute shows that no copy shared the tail object.
func judge(o observation) ([]string, error) {
	growth := o.Last - o.First
	switch {
	case o.First <= 0 || o.Last <= 0:
		return nil, fmt.Errorf("condition not established: the tail object has no references: %+v", o)
	case growth >= 16*copies:
		return []string{"the references of deleted copies stay in the attribute of the tail object"}, nil
	case growth > -64 && growth < 64:
		return nil, nil
	}
	return nil, fmt.Errorf("the attribute has grown by %d bytes with %d copies", growth, copies)
}
