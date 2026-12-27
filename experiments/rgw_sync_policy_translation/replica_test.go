package rgw_sync_policy_translation_test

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

const noSuchKey = "<Error><Code>NoSuchKey</Code></Error>"

// replicaServer gives the answers in order and repeats the last one.
func replicaServer(t *testing.T, answers ...http.HandlerFunc) harness.S3HTTPClient {
	t.Helper()
	next := make(chan http.HandlerFunc, len(answers))
	for _, answer := range answers {
		next <- answer
	}
	last := answers[len(answers)-1]
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case answer := <-next:
			answer(w, r)
		default:
			last(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return harness.S3HTTPClient{Endpoint: server.URL, Region: "test", HTTP: &http.Client{Timeout: 200 * time.Millisecond}}
}

func answer(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func disconnect(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }

func stall(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }

func truncate(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Length", "100")
	_, _ = io.WriteString(w, "bytes")
}

func TestPollReplica(t *testing.T) {
	absent, present := answer(http.StatusNotFound, noSuchKey), answer(http.StatusOK, "bytes")
	for _, tc := range []struct {
		name                 string
		answers              []http.HandlerFunc
		unavailable, invalid bool
	}{
		{"arrives", []http.HandlerFunc{absent, present}, false, false},
		{"server error", []http.HandlerFunc{answer(http.StatusServiceUnavailable, ""), present}, true, false},
		{"lost connection", []http.HandlerFunc{disconnect, present}, true, false},
		{"timeout", []http.HandlerFunc{stall, present}, true, false},
		{"truncated answer", []http.HandlerFunc{truncate, present}, true, false},
		{"wrong bytes", []http.HandlerFunc{answer(http.StatusOK, "other")}, false, true},
		{"refused", []http.HandlerFunc{answer(http.StatusForbidden, "<Error><Code>AccessDenied</Code></Error>")}, false, true},
		{"missing bucket", []http.HandlerFunc{answer(http.StatusNotFound, "<Error><Code>NoSuchBucket</Code></Error>")}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			unavailable, err := pollReplica(t.Context(), time.Minute, time.Millisecond, replicaServer(t, tc.answers...), "/bucket/key", []byte("bytes"))
			if (unavailable != nil) != tc.unavailable || (err != nil) != tc.invalid {
				t.Fatalf("unavailable %v, error %v; want unavailable=%t, invalid=%t", unavailable, err, tc.unavailable, tc.invalid)
			}
		})
	}
}

// The end of the wait is no result: the caller's own read decides, and it must
// not take an unavailable gateway for an absent object.
func TestPollReplicaEndsWithoutAResult(t *testing.T) {
	absent := replicaServer(t, answer(http.StatusNotFound, noSuchKey))
	if unavailable, err := pollReplica(t.Context(), 50*time.Millisecond, time.Millisecond, absent, "/bucket/key", nil); unavailable != nil || err != nil {
		t.Errorf("absent replica: %v, %v", unavailable, err)
	}
	if _, found, err := getObject(t.Context(), absent, "/bucket/key"); found || err != nil {
		t.Errorf("read of an absent object: found=%t, %v", found, err)
	}
	broken := replicaServer(t, answer(http.StatusInternalServerError, noSuchKey))
	if unavailable, err := pollReplica(t.Context(), 50*time.Millisecond, time.Millisecond, broken, "/bucket/key", nil); unavailable == nil || err != nil {
		t.Errorf("unavailable gateway: %v, %v", unavailable, err)
	}
	if _, _, err := getObject(t.Context(), broken, "/bucket/key"); !errors.Is(err, errUnavailable) {
		t.Errorf("read from an unavailable gateway: %v", err)
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := pollReplica(canceled, time.Minute, time.Millisecond, absent, "/bucket/key", nil); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled experiment: %v", err)
	}
}
