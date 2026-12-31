package encrypted_multipart_transition

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"testing"
)

func TestFirstDifference(t *testing.T) {
	for name, test := range map[string]struct {
		got, want string
		index     int
	}{
		"equal":         {"abcdef", "abcdef", -1},
		"empty":         {"", "", -1},
		"first byte":    {"xbcdef", "abcdef", 0},
		"middle byte":   {"abcXef", "abcdef", 3},
		"short body":    {"abc", "abcdef", 3},
		"long body":     {"abcdefgh", "abcdef", 6},
		"nothing read":  {"", "abcdef", 0},
		"differs early": {"aXcdeY", "abcdef", 1},
	} {
		if got := firstDifference([]byte(test.got), []byte(test.want)); got != test.index {
			t.Errorf("%s: firstDifference(%q, %q) = %d, want %d", name, test.got, test.want, got, test.index)
		}
	}
}

// Only the expected status, range and length make an answer complete. The first
// mismatch is an offset in the object.
func TestAnswer(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789"), 40)
	whole, part := wholeObject(data), byteRange(data, 100, 260)
	corrupt := func(b []byte, at int) []byte {
		c := bytes.Clone(b)
		c[at] ^= 0xff
		return c
	}
	for name, test := range map[string]struct {
		answer          answer
		complete, exact bool
		mismatch        int
	}{
		"whole":                 {newAnswer(whole, http.StatusOK, "", data, nil), true, true, -1},
		"range":                 {newAnswer(part, http.StatusPartialContent, "bytes 100-260/400", data[100:261], nil), true, true, -1},
		"whole corrupted":       {newAnswer(whole, http.StatusOK, "", corrupt(data, 333), nil), true, false, 333},
		"range corrupted":       {newAnswer(part, http.StatusPartialContent, "bytes 100-260/400", corrupt(data[100:261], 50), nil), true, false, 150},
		"cut off":               {newAnswer(whole, http.StatusOK, "", data[:128], io.ErrUnexpectedEOF), false, false, 128},
		"truncated":             {newAnswer(whole, http.StatusOK, "", data[:128], nil), false, false, 128},
		"error after all bytes": {newAnswer(whole, http.StatusOK, "", data, io.ErrUnexpectedEOF), false, false, -1},
		"server error":          {newAnswer(whole, http.StatusInternalServerError, "", []byte("<Error/>"), nil), false, false, 0},
		"range answered as 200": {newAnswer(part, http.StatusOK, "", data, nil), false, false, 261},
		"other content range":   {newAnswer(part, http.StatusPartialContent, "bytes 100-260/401", data[100:261], nil), false, false, -1},
		"transport failure":     {newAnswer(whole, 0, "", nil, errors.New("connection reset")), false, false, 0},
	} {
		if test.answer.complete() != test.complete || test.answer.exact() != test.exact || test.answer.Mismatch != test.mismatch {
			t.Errorf("%s: %v: complete %t, exact %t, want %t, %t and the mismatch %d", name, test.answer, test.answer.complete(), test.answer.exact(), test.complete, test.exact, test.mismatch)
		}
	}
}
