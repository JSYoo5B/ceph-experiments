package rgw_sync_lease_lapse_test

import (
	"bytes"
	"fmt"
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

func missingObject(status int, got, want []byte, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	if status == http.StatusOK && bytes.Equal(got, want) {
		return false, nil
	}
	if status == http.StatusNotFound && harness.RGWBackendErrorCode(got) == "NoSuchKey" {
		return true, nil
	}
	return false, fmt.Errorf("unexpected GET response (HTTP %d, %d bytes)", status, len(got))
}

func TestMissingObject(t *testing.T) {
	for _, tc := range []struct {
		name          string
		status        int
		body          string
		err           error
		missing, fail bool
	}{
		{"match", 200, "expected", nil, false, false},
		{"missing", 404, "<Error><Code>NoSuchKey</Code></Error>", nil, true, false},
		{"bucket", 404, "<Error><Code>NoSuchBucket</Code></Error>", nil, false, true},
		{"unknown", 404, "", nil, false, true},
		{"denied", 403, "", nil, false, true},
		{"unavailable", 503, "", nil, false, true},
		{"wrong bytes", 200, "other", nil, false, true},
		{"read failed", 404, "<Error><Code>NoSuchKey</Code></Error>", fmt.Errorf("partial"), false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := missingObject(tc.status, []byte(tc.body), []byte("expected"), tc.err)
			if got != tc.missing || (err != nil) != tc.fail {
				t.Fatalf("missing=%v err=%v", got, err)
			}
		})
	}
}
