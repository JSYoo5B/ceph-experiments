package rgw_single_part_multipart_read_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptrace"
	"strings"
	"testing"
	"testing/iotest"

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
		{"zero count", response(200, "2", "0", "ab"), head, false},
		{"missing GET count", response(200, "2", "", "ab"), head, false},
		{"wrong GET length", response(200, "1", "1", "ab"), head, false},
		{"refused valid part", response(400, "2", "1", "ab"), head, false},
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
	if checkPart(get, head, []byte("ab"), 2) == nil {
		t.Error("accepted a one-part count for the two-part control")
	}
	if err := checkPart(response(200, "2", "2", "ab"), response(200, "2", "2", ""), []byte("ab"), 2); err != nil {
		t.Error(err)
	}
}

func TestOutOfRangeControl(t *testing.T) {
	const refusal = "<Error><Code>InvalidPart</Code></Error>"
	for _, tc := range []struct {
		status int
		body   string
		valid  bool
	}{
		{400, refusal, true}, {0, "", false}, {400, "", false}, {200, refusal, false},
		{503, "<Error><Code>ServiceUnavailable</Code></Error>", false},
		{403, "<Error><Code>AccessDenied</Code></Error>", false},
		{400, "<Error><Code>InvalidRequest</Code></Error>", false},
		{400, "<Error><Code>InvalidPart</Code>", false},
		{400, "<Result><Code>InvalidPart</Code></Result>", false},
		{400, refusal + refusal, false},
	} {
		if err := checkOutOfRange(harness.RGWBackendResponse{Code: tc.status, Body: []byte(tc.body)}); (err == nil) != tc.valid {
			t.Errorf("HTTP %d %q: %v", tc.status, tc.body, err)
		}
	}
}

func TestManifest(t *testing.T) {
	if err := checkManifest([]byte(`{"manifest":{"rules":[{"val":{"start_part_num":1}}]}}`)); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"", "{}", `{"manifest":{"rules":[]}}`, `{"manifest":{"rules":[{"val":{"start_part_num":2}}]}}`} {
		if checkManifest([]byte(raw)) == nil {
			t.Errorf("accepted %q", raw)
		}
	}
}

func TestVersion(t *testing.T) {
	for _, tc := range []struct {
		image, version string
		valid          bool
	}{
		{"local:build", "ceph version 19.2.0 (build)", true},
		{"quay.io/ceph/ceph:v20.2.5", "ceph version 20.2.5", true},
		{"quay.io/ceph/ceph:v20.2.5", "ceph version 19.2.0", false},
		{"local:build", "", false},
		{"local:build", "ceph version 18.2.7", false},
	} {
		if err := checkVersion(tc.image, tc.version); (err == nil) != tc.valid {
			t.Errorf("%s %q: %v", tc.image, tc.version, err)
		}
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestReadFailures(t *testing.T) {
	for _, tc := range []struct {
		phase   string
		written bool
		status  int
		cause   error
	}{
		{"before confirmed write", false, 0, context.DeadlineExceeded},
		{"after write", true, 0, context.DeadlineExceeded},
		{"after write", true, 0, io.ErrUnexpectedEOF},
		{"reading HTTP 200 body", true, 200, io.ErrUnexpectedEOF},
		{"reading HTTP 206 body after 2 bytes", true, 206, context.DeadlineExceeded},
		{"missing HTTP status", true, 0, nil},
	} {
		client := &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
			if tc.written {
				httptrace.ContextClientTrace(req.Context()).WroteRequest(httptrace.WroteRequestInfo{})
			}
			if tc.status == 0 && tc.cause != nil {
				return nil, tc.cause
			}
			var body io.Reader = strings.NewReader("ab")
			if tc.cause != nil {
				body = io.MultiReader(body, iotest.ErrReader(tc.cause))
			}
			return &http.Response{StatusCode: tc.status, Body: io.NopCloser(body)}, nil
		})}
		req, err := http.NewRequest("GET", "https://example.invalid/object", nil)
		if err != nil {
			t.Fatal(err)
		}
		got, err := sendRead(client, req)
		if err == nil || !strings.Contains(err.Error(), tc.phase) || tc.cause != nil && !errors.Is(err, tc.cause) || got.Code != 0 || len(got.Body) != 0 {
			t.Errorf("%s: response=%v err=%v", tc.phase, got, err)
		}
	}
}

func TestMetadata(t *testing.T) {
	whole := harness.RGWBackendResponse{Code: 200, Headers: http.Header{"Etag": {"abc-1"}, "Content-Length": {"2"}}, Body: []byte("ab")}
	head := whole
	head.Body = nil
	if err := checkMetadata(whole, head); err != nil {
		t.Fatal(err)
	}
	if checkMetadata(whole, whole) == nil {
		t.Error("accepted a HEAD body")
	}
	for _, key := range []string{"ETag", "Content-Length"} {
		head.Headers = whole.Headers.Clone()
		head.Headers.Del(key)
		if checkMetadata(whole, head) == nil {
			t.Errorf("accepted missing %s", key)
		}
		head.Headers.Set(key, "wrong")
		if checkMetadata(whole, head) == nil {
			t.Errorf("accepted wrong %s", key)
		}
	}
}
