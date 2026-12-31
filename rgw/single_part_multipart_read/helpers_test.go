package single_part_multipart_read

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParseProcessStat(t *testing.T) {
	const tail = " S 0 1 1 0 -1 4194560 5210 0 12 0 731 248 0 0 20 0 610 0 1234567 2147483648 30000 18446744073709551615 1 1 0 0 0 0 0 4096 18760 0 0 0 17 3 0 0 0 0 0"
	for name, c := range map[string]struct {
		text    string
		want    process
		wantErr bool
	}{
		"radosgw":               {"1 (radosgw)" + tail, 1234567, false},
		"name with parentheses": {"1 (a) b (c))" + tail, 1234567, false},
		"no name":               {"1 radosgw" + tail, 0, true},
		"short":                 {"1 (radosgw) S 0 1 1", 0, true},
		"not a number":          {"1 (radosgw)" + strings.Replace(tail, " 1234567 ", " x ", 1), 0, true},
		"empty":                 {"", 0, true},
	} {
		if got, err := parseProcessStat(c.text); (err != nil) != c.wantErr || got != c.want {
			t.Errorf("%s: %d, %v", name, got, err)
		}
	}
}

func TestIsPart(t *testing.T) {
	get := answer{Method: http.MethodGet, Part: 1, Ended: true, Status: http.StatusPartialContent, Length: 10, PartsCount: "1", Bytes: 10, Right: true, Want: 10}
	for name, c := range map[string]struct {
		change func(*answer)
		want   bool
	}{
		"status 206":          {func(*answer) {}, true},
		"status 200":          {func(a *answer) { a.Status = http.StatusOK }, true},
		"HEAD without a body": {func(a *answer) { a.Method, a.Bytes, a.Right = http.MethodHead, 0, false }, true},
		"not ended":           {func(a *answer) { a.Ended = false }, false},
		"an error":            {func(a *answer) { a.Status, a.Code = http.StatusBadRequest, "InvalidPart" }, false},
		"another length":      {func(a *answer) { a.Length = 9 }, false},
		"other bytes":         {func(a *answer) { a.Right = false }, false},
		"another part count":  {func(a *answer) { a.PartsCount = "0" }, false},
		"no part count":       {func(a *answer) { a.PartsCount = "" }, false},
		"HEAD, wrong length":  {func(a *answer) { a.Method, a.Length = http.MethodHead, 0 }, false},
	} {
		a := get
		c.change(&a)
		if got := a.isPart("1"); got != c.want {
			t.Errorf("%s: %t", name, got)
		}
	}
}

// TestSend tells apart a request that never left the client, which is an error, and one that
// reached the server and got no whole answer.
func TestSend(t *testing.T) {
	const deadline = 300 * time.Millisecond
	part := []byte("0123456789")
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/silent":
			<-release
		case "/stalled":
			w.Header().Set("Content-Length", "10")
			w.Header().Set("X-Amz-Mp-Parts-Count", "1")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(part[:3])
			w.(http.Flusher).Flush()
			<-release
		case "/refused":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte("<Error><Code>InvalidPart</Code></Error>"))
		default:
			w.Header().Set("X-Amz-Mp-Parts-Count", "1")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(part)
		}
	}))
	defer server.Close()
	defer close(release)
	// A transport that never gets as far as a connection.
	stuck := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	for name, c := range map[string]struct {
		client  *http.Client
		url     string
		want    answer
		wantErr bool
	}{
		"not written":          {stuck, server.URL, answer{}, true},
		"no connection":        {&http.Client{}, "http://127.0.0.1:1", answer{}, true},
		"no header":            {server.Client(), server.URL + "/silent", answer{}, false},
		"header, stalled body": {server.Client(), server.URL + "/stalled", answer{Status: http.StatusPartialContent, Length: 10, PartsCount: "1", Bytes: 3}, false},
		"answered":             {server.Client(), server.URL + "/part", answer{Ended: true, Status: http.StatusPartialContent, Length: 10, PartsCount: "1", Bytes: 10, Right: true}, false},
		"refused":              {server.Client(), server.URL + "/refused", answer{Ended: true, Status: http.StatusBadRequest, Length: 39, Code: "InvalidPart", Bytes: 39}, false},
	} {
		request, err := http.NewRequest(http.MethodGet, c.url, nil)
		if err != nil {
			t.Fatal(err)
		}
		c.want.Method, c.want.Want = http.MethodGet, len(part)
		if got, err := send(t.Context(), c.client, request, deadline, part); got != c.want || (err != nil) != c.wantErr {
			t.Errorf("%s: %+v, %v, want %+v", name, got, err, c.want)
		}
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
