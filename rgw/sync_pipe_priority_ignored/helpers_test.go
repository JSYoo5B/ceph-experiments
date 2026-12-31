package sync_pipe_priority_ignored

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// serve gives the answers in order and repeats the last one.
func serve(t *testing.T, answers ...http.HandlerFunc) harness.S3Client {
	t.Helper()
	next := make(chan http.HandlerFunc, len(answers))
	for _, answer := range answers {
		next <- answer
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case answer := <-next:
			answer(w, r)
		default:
			answers[len(answers)-1](w, r)
		}
	}))
	t.Cleanup(server.Close)
	return harness.S3Client{Endpoint: server.URL, Region: "test", HTTP: &http.Client{Timeout: 200 * time.Millisecond}}
}

func answer(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func TestPollReplica(t *testing.T) {
	errAny := errors.New("any error")
	absent, present := answer(http.StatusNotFound, "<Error><Code>NoSuchKey</Code></Error>"), answer(http.StatusOK, "content")
	for name, c := range map[string]struct {
		answers []http.HandlerFunc
		want    error
	}{
		"arrives":         {answers: []http.HandlerFunc{absent, present}},
		"server error":    {answers: []http.HandlerFunc{answer(http.StatusServiceUnavailable, ""), present}},
		"lost connection": {answers: []http.HandlerFunc{func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }, present}},
		"timeout":         {answers: []http.HandlerFunc{func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }, present}},
		"never arrives":   {answers: []http.HandlerFunc{absent}, want: errNoReplica},
		"never available": {answers: []http.HandlerFunc{answer(http.StatusInternalServerError, "")}, want: errUnavailable},
		"other content":   {answers: []http.HandlerFunc{answer(http.StatusOK, "other")}, want: errAny},
		"refused":         {answers: []http.HandlerFunc{answer(http.StatusForbidden, "<Error><Code>AccessDenied</Code></Error>")}, want: errAny},
		"no bucket":       {answers: []http.HandlerFunc{answer(http.StatusNotFound, "<Error><Code>NoSuchBucket</Code></Error>")}, want: errAny},
	} {
		t.Run(name, func(t *testing.T) {
			err := pollReplica(t.Context(), time.Second, time.Millisecond, serve(t, c.answers...), "/bucket/key", []byte("content"))
			if (err != nil) != (c.want != nil) || c.want != errAny && !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
		})
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := pollReplica(canceled, time.Minute, time.Millisecond, serve(t, absent), "/bucket/key", nil); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled test: %v", err)
	}
}

func TestListedClass(t *testing.T) {
	const listing = `<ListBucketResult><Contents><Key>a</Key><StorageClass>STANDARD_IA</StorageClass></Contents></ListBucketResult>`
	if class, err := listedClass([]byte(listing), "a"); class != "STANDARD_IA" || err != nil {
		t.Errorf("got %q, %v", class, err)
	}
	if class, err := listedClass([]byte(listing), "b"); err == nil {
		t.Errorf("absent object: got %q", class)
	}
}
