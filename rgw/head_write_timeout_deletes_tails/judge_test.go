package head_write_timeout_deletes_tails_test

import (
	"fmt"
	"net/http"
)

const size = 12 << 20

// object has the statuses of a HEAD and a GET request, and the error code of the latter.
// Right tells whether the answer is the data.
type object struct {
	Head, Get int
	Code      string
	Right     bool
}

var (
	whole = object{Head: http.StatusOK, Get: http.StatusOK, Right: true}
	// empty is an object whose head has no data and whose tail objects do not exist. The
	// gateway finds this out before it has sent any data.
	empty = object{Head: http.StatusOK, Get: http.StatusNotFound, Code: "NoSuchKey"}
)

// judge returns the symptom that an object exists without all its data.
func judge(late object) ([]string, error) {
	switch late {
	case whole:
		return nil, nil
	case empty:
		return []string{"the object is there, but its data is missing"}, nil
	}
	return nil, fmt.Errorf("the object after the late write: %+v", late)
}
