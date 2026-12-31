package long_key_location_leaks_memory

import (
	"encoding/xml"
	"strings"
	"testing"
)

const bucket = "tc-location"

// location compares the Location of an answer with the address of the object. It has
// only lengths, because the text can be memory of the gateway.
type location struct {
	// Want and Got are the lengths of both, and Common that of their common start.
	Want, Got, Common int
	// Valid tells whether the answer is a valid document.
	Valid bool
}

func (l location) right() bool { return l.Valid && l.Got == l.Want && l.Common == l.Want }

// compareLocation finds the Location in the bytes of an answer.
func compareLocation(body, want string) location {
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

func requireRight(t *testing.T, l location) {
	t.Helper()
	if !l.right() {
		t.Fatalf("control not established: the Location of a short key: %+v", l)
	}
}

func requireLongerThan(t *testing.T, address string, buffer int) {
	t.Helper()
	if len(address) <= buffer {
		t.Fatalf("condition not established: the address has only %d characters", len(address))
	}
}
