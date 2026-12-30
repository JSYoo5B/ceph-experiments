package unordered_listing_skips_entries_test

import "fmt"

// judge returns the symptom that the unordered listing misses one object. The
// bucket has 2100 entries, so an affected gateway passes one end of a part of 1100
// and skips the entry after it. A listing that misses more objects failed in
// another way. It must not have other keys, or one key twice.
func judge(listed []string) ([]string, error) {
	missing, extra := compare(listed)
	switch {
	case len(extra) > 0:
		return nil, fmt.Errorf("the listing has keys in excess: %v", extra)
	case len(missing) > 1:
		return nil, fmt.Errorf("the listing misses %d of %d objects, more than the one after the first part", len(missing), objects)
	case len(missing) == 1:
		return []string{fmt.Sprintf("the unordered listing misses one of %d objects", objects)}, nil
	}
	return nil, nil
}
