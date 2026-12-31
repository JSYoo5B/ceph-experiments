package mirror_demote_restart

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestCopyCompleted(t *testing.T) {
	const listing = `[{"id":7,"name":"copy","namespace":{"type":"mirror","state":"demoted","complete":false,"primary_mirror_uuid":"src","primary_snap_id":6}}]`
	snapshots, err := decodeSnapshots([]byte(listing))
	if err != nil {
		t.Fatal(err)
	}
	stopped, incomplete := incompleteDemotion(snapshots)
	if !incomplete {
		t.Fatalf("missed the incomplete copy: %+v", snapshots)
	}
	for name, c := range map[string]struct {
		listing          string
		completed, fails bool
	}{
		"incomplete":               {listing: listing},
		"complete":                 {listing: strings.Replace(listing, "false", "true", 1), completed: true},
		"no JSON":                  {listing: "rbd: connection lost", fails: true},
		"null":                     {listing: "null", fails: true},
		"gone":                     {listing: "[]", fails: true},
		"copy of another snapshot": {listing: strings.Replace(listing, `"primary_snap_id":6`, `"primary_snap_id":8`, 1), fails: true},
		"copy from another mirror": {listing: strings.Replace(listing, `"src"`, `"other"`, 1), fails: true},
		"no completion field":      {listing: strings.Replace(listing, "false", "null", 1), fails: true},
	} {
		snapshots, err := decodeSnapshots([]byte(c.listing))
		completed := false
		if err == nil {
			completed, err = copyCompleted(snapshots, stopped)
		}
		if completed != c.completed || (err != nil) != c.fails {
			t.Errorf("%s: %t, %v", name, completed, err)
		}
	}
}

func TestDecodeImages(t *testing.T) {
	if names, err := decodeImages([]byte(`["resumed","removed"]`)); err != nil || !slices.Equal(names, []string{"resumed", "removed"}) {
		t.Errorf("got %q, %v", names, err)
	}
	if names, err := decodeImages([]byte(`[]`)); err != nil || len(names) != 0 {
		t.Errorf("no images: %q, %v", names, err)
	}
	for _, listing := range []string{`null`, `[null]`, `{"images":[]}`} {
		if names, err := decodeImages([]byte(listing)); err == nil {
			t.Errorf("accepted %s as %q", listing, names)
		}
	}
}

func TestLastState(t *testing.T) {
	const bound = time.Minute
	failed := errors.New("connection lost")
	for name, c := range map[string]struct {
		parent  time.Duration
		read    func(atEnd bool) (string, bool, error)
		want    string
		wantErr error
		full    bool
	}{
		"final at once": {read: func(bool) (string, bool, error) { return "final", true, nil }, want: "final"},
		"never final":   {read: func(bool) (string, bool, error) { return "open", false, nil }, want: "open", full: true},
		"final at the end": {read: func(atEnd bool) (string, bool, error) {
			if atEnd {
				return "final", true, nil
			}
			return "open", false, nil
		}, want: "final", full: true},
		"no answer": {read: func(bool) (string, bool, error) { return "", false, failed }, wantErr: failed},
		"no answer at the end": {read: func(atEnd bool) (string, bool, error) {
			if atEnd {
				return "", false, failed
			}
			return "open", false, nil
		}, wantErr: failed, full: true},
		"the test ends before": {parent: bound / 2, read: func(bool) (string, bool, error) { return "open", false, nil }, want: "open", wantErr: context.DeadlineExceeded},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := t.Context()
				if c.parent != 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, c.parent)
					defer cancel()
				}
				start := time.Now()
				got, err := lastState(ctx, bound, time.Second, 5*time.Second, func(context.Context) (string, bool, error) {
					return c.read(time.Since(start) >= bound)
				})
				if got != c.want || !errors.Is(err, c.wantErr) || (time.Since(start) >= bound) != c.full {
					t.Fatalf("got %q, %v after %s", got, err, time.Since(start))
				}
			})
		})
	}
}
