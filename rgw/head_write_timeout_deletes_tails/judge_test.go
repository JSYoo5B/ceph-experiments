package head_write_timeout_deletes_tails_test

import (
	"fmt"
	"net/http"
)

const size = 12 << 20

// object has the answers to a HEAD and a GET request. Length is the number of bytes that
// arrived, and Right tells whether they are the data.
type object struct {
	Head, Get, Length int
	Right             bool
}

var whole = object{http.StatusOK, http.StatusOK, size, true}

// judge returns the symptom that an object exists without all its data.
func judge(late object) ([]string, error) {
	switch {
	case late == whole:
		return nil, nil
	case late.Head == http.StatusOK && late.Length < size:
		return []string{"the object is there, but its data is missing"}, nil
	}
	return nil, fmt.Errorf("the object after the late write: %+v", late)
}
