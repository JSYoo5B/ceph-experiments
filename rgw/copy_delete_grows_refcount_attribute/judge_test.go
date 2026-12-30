package copy_delete_grows_refcount_attribute_test

import "fmt"

const copies = 500

// judge returns the symptom that the attribute grows with each copy. A reference is the tag
// of a request, which has more than 16 bytes.
func judge(growth int) ([]string, error) {
	switch {
	case growth >= 16*copies:
		return []string{"the references of deleted copies stay in the attribute of the tail object"}, nil
	case growth > -64 && growth < 64:
		return nil, nil
	}
	return nil, fmt.Errorf("the attribute has grown by %d bytes with %d copies", growth, copies)
}
