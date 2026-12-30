package append_other_storage_class_unreadable_test

import (
	"fmt"
	"net/http"
)

// reply is the answer to a request, or Lost if the connection ended before the
// whole answer arrived.
type reply struct {
	Status int
	Body   string
	Lost   bool
}

// complete reports whether the answer has both parts.
func (r reply) complete() bool {
	first, second := parts()
	return !r.Lost && r.Status == http.StatusOK && r.Body == first+second
}

// String leaves out the bytes of the object.
func (r reply) String() string {
	return fmt.Sprintf("status %d, %d bytes, complete %t", r.Status, len(r.Body), !r.Lost)
}

// judge returns the symptom that the object with two storage classes cannot be
// read: the GET reports an error, or its answer ends before the second part.
// control is the object without a class, which must have both parts.
func judge(control, mixed reply) ([]string, error) {
	first, _ := parts()
	switch {
	case !control.complete():
		return nil, fmt.Errorf("control not established: the object without a storage class: %v", control)
	case mixed.complete():
		return nil, nil
	case mixed.Status == http.StatusNotFound && !mixed.Lost:
		return []string{"the object with two storage classes cannot be found"}, nil
	case mixed.Status == http.StatusOK && len(mixed.Body) <= len(first) && mixed.Body == first[:len(mixed.Body)]:
		return []string{"the answer for the object with two storage classes ends before the second part"}, nil
	}
	return nil, fmt.Errorf("the object with two storage classes failed in another way: %v", mixed)
}
