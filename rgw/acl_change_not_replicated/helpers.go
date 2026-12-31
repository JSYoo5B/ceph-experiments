package acl_change_not_replicated

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "/tc-acl"

// put sends a PUT of the owner without a body.
func put(lab *harness.Lab, zone harness.S3Client, path string, headers http.Header) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, zone, "s3", http.MethodPut, path, nil, headers), http.StatusOK)
}

// waitSynced waits until the second zone has caught up with the first one.
func waitSynced(lab *harness.Lab) {
	lab.T.Helper()
	if _, err := lab.Realm.WaitSyncReady(lab.Ctx, "second", "first"); err != nil {
		lab.T.Fatalf("condition not established: the second zone has not caught up: %v", err)
	}
}

// waitPublic waits up to five minutes until the zone returns the object without credentials.
func waitPublic(lab *harness.Lab, zone harness.S3Client, path string) {
	lab.T.Helper()
	if status := getAnonymously(lab, zone, path, http.StatusOK, 5*time.Minute); status != http.StatusOK {
		lab.T.Fatalf("condition not established: a GET of %s without credentials has the status %d", path, status)
	}
}

// getAnonymously repeats a GET without credentials until it has the status want, at most for
// bound. It returns the last status, which is 0 for a GET without an answer.
func getAnonymously(lab *harness.Lab, zone harness.S3Client, path string, want int, bound time.Duration) int {
	lab.T.Helper()
	last, _ := harness.Poll(lab.Ctx, bound, 20*time.Second, time.Second, func(ctx context.Context) (int, bool, error) {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, zone.Endpoint+path, nil)
		if err != nil {
			return 0, false, err
		}
		response, err := zone.HTTP.Do(request)
		if err != nil {
			return 0, false, nil
		}
		return response.StatusCode, response.StatusCode == want, response.Body.Close()
	})
	lab.T.Logf("GET %s%s without credentials: %d", zone.Endpoint, path, last.Value)
	return last.Value
}

func getAsOwner(lab *harness.Lab, zone harness.S3Client, path string) int {
	lab.T.Helper()
	return harness.S3Do(lab.T, lab.Ctx, zone, "s3", http.MethodGet, path, nil, nil).Code
}

func requireStatus(t *testing.T, request string, got, want int) {
	t.Helper()
	if got != want {
		t.Fatalf("control not established: %s has the status %d, want %d", request, got, want)
	}
}
