package long_key_location_leaks_memory_test

import (
	"encoding/xml"
	"fmt"
	"strings"
)

// buffer is the number of characters that fit into the buffer of an affected
// version.
const buffer = 1023

// location compares the Location of an answer with the address of the object. It has
// only lengths, because the text can be memory of the gateway.
type location struct {
	// Want and Got are the lengths of both, and Common that of their common start.
	Want, Got, Common int
	// Valid tells whether the answer is a valid document.
	Valid bool
}

func (l location) right() bool { return l.Valid && l.Got == l.Want && l.Common == l.Want }

// compare finds the Location in the bytes of an answer.
func compare(body, want string) location {
	var document struct{}
	l := location{Want: len(want), Valid: xml.Unmarshal([]byte(body), &document) == nil}
	_, after, _ := strings.Cut(body, "<Location>")
	got, _, found := strings.Cut(after, "</Location>")
	if !found {
		return l
	}
	l.Got = len(got)
	for l.Common < min(len(got), len(want)) && got[l.Common] == want[l.Common] {
		l.Common++
	}
	return l
}

// judge returns the symptom that the address of the long key is only right up to the
// end of the buffer and has other bytes behind it.
func judge(short, long location) ([]string, error) {
	switch {
	case !short.right():
		return nil, fmt.Errorf("control not established: the address of the short key: %+v", short)
	case long.Want <= buffer:
		return nil, fmt.Errorf("condition not established: the address has only %d characters", long.Want)
	case long.Common == buffer && long.Got > buffer:
		return []string{"the address of a long key ends with other memory of the gateway"}, nil
	case !long.right():
		return nil, fmt.Errorf("the address of the long key: %+v", long)
	}
	return nil, nil
}
