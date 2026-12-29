package unordered_listing_skips_entries_test

import "fmt"

// judge returns the symptom that the unordered listing misses objects. It must
// not have other keys, or one key twice.
func judge(listed []string) ([]string, error) {
	missing, extra := compare(listed)
	switch {
	case len(extra) > 0:
		return nil, fmt.Errorf("the listing has keys in excess: %v", extra)
	case len(missing) > 0:
		return []string{fmt.Sprintf("the unordered listing misses %d of %d objects", len(missing), objects)}, nil
	}
	return nil, nil
}
