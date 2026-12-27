package rgw_single_part_multipart_read_test

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

func TestWhole(t *testing.T) {
	parts := [][]byte{[]byte("ab"), []byte("c")}
	for _, tc := range []struct {
		name              string
		status            int
		length, tag, body string
		valid             bool
	}{
		{"complete", 200, "3", `"abcd-2"`, "abc", true},
		{"missing", 0, "", "", "", false},
		{"partial", 206, "3", "abcd-2", "abc", false},
		{"missing length", 200, "", "abcd-2", "abc", false},
		{"missing tag", 200, "3", "", "abc", false},
		{"wrong count", 200, "3", "abcd-1", "abc", false},
		{"wrong bytes", 200, "3", "abcd-2", "cba", false},
		{"missing body", 200, "3", "abcd-2", "", false},
	} {
		r := harness.RGWBackendResponse{Code: tc.status, Body: []byte(tc.body), Headers: http.Header{}}
		r.Headers.Set("Content-Length", tc.length)
		r.Headers.Set("ETag", tc.tag)
		if err := checkWhole(r, parts); (err == nil) != tc.valid {
			t.Errorf("%s: valid=%v, got %v", tc.name, tc.valid, err)
		}
	}
}

func TestPart(t *testing.T) {
	response := func(status int, length, count, body string) harness.RGWBackendResponse {
		return harness.RGWBackendResponse{Code: status, Body: []byte(body), Headers: http.Header{"Content-Length": {length}, "X-Amz-Mp-Parts-Count": {count}}}
	}
	get := response(200, "2", "1", "ab")
	head := response(200, "2", "1", "")
	var missing harness.RGWBackendResponse
	for _, tc := range []struct {
		name      string
		get, head harness.RGWBackendResponse
		valid     bool
	}{
		{"complete", get, head, true},
		{"partial content", response(206, "2", "1", "ab"), response(206, "2", "1", ""), true},
		{"missing GET", missing, head, false},
		{"missing HEAD", get, missing, false},
		{"missing GET length", response(200, "", "1", "ab"), head, false},
		{"missing HEAD count", get, response(200, "2", "", ""), false},
		{"wrong length", get, response(200, "3", "1", ""), false},
		{"wrong count", response(200, "2", "2", "ab"), head, false},
		{"wrong bytes", response(200, "2", "1", "ba"), head, false},
		{"missing bytes", response(200, "2", "1", ""), head, false},
		{"HEAD body", get, get, false},
		{"error status", response(500, "2", "1", "ab"), head, false},
	} {
		if err := checkPart(tc.get, tc.head, []byte("ab"), 1); (err == nil) != tc.valid {
			t.Errorf("%s: valid=%v, got %v", tc.name, tc.valid, err)
		}
	}
	if err := checkPart(response(200, "2", "2", "ab"), response(200, "2", "2", ""), []byte("ab"), 2); err != nil {
		t.Error(err)
	}
}

func TestOutOfRangeControl(t *testing.T) {
	if err := checkOutOfRange(400, "InvalidPart"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		status int
		code   string
	}{{0, ""}, {400, ""}, {200, "InvalidPart"}, {400, "InvalidRequest"}} {
		if checkOutOfRange(tc.status, tc.code) == nil {
			t.Errorf("accepted %d %q", tc.status, tc.code)
		}
	}
}
