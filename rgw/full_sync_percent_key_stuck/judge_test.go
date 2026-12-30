package full_sync_percent_key_stuck_test

import "fmt"

// page is the number of names on a page of a listing.
const page = 1000

// judge returns the symptom that the second zone only has the first page of the
// bucket. control and got are the numbers of objects that it has of the bucket
// without and with percent signs.
func judge(control, got int) ([]string, error) {
	switch {
	case control != objects:
		return nil, fmt.Errorf("control not established: %d of %d objects without a percent sign arrived", control, objects)
	case got == page:
		return []string{"the full sync stops after the first page of 1000 objects"}, nil
	case got != objects:
		return nil, fmt.Errorf("%d of %d objects with a percent sign arrived, want %d or all", got, objects, page)
	}
	return nil, nil
}
