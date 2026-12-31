package datalog_add_entry_deadlock

import (
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// A request without an answer has one of these instead of a status.
const (
	// silent is a request that the client gave up after its timeout (setup.yaml).
	silent = 0
	// broken is any other error of the connection.
	broken = -1
)

// statuses are the statuses of the uploads.
type statuses []int

func (s statuses) all(status int) bool {
	for _, got := range s {
		if got != status {
			return false
		}
	}
	return len(s) > 0
}

// send returns the status of a request, silent or broken.
func send(lab *harness.Lab, client harness.S3Client, method, path, body string) int {
	request, err := http.NewRequestWithContext(lab.Ctx, method, client.Endpoint+path, strings.NewReader(body))
	if err != nil {
		lab.T.Error(err)
		return broken
	}
	harness.S3Sign(request, client, []byte(body), time.Now().UTC(), "s3")
	response, err := client.HTTP.Do(request)
	if err != nil {
		lab.T.Logf("%s %s: %v", method, path, err)
		var stopped net.Error
		if lab.Ctx.Err() == nil && errors.As(err, &stopped) && stopped.Timeout() {
			return silent
		}
		return broken
	}
	_ = response.Body.Close()
	return response.StatusCode
}

func createBucket(lab *harness.Lab, client harness.S3Client, bucket string) {
	lab.T.Helper()
	requireStatus(lab.T, send(lab, client, http.MethodPut, bucket, ""), http.StatusOK)
}

// startUploads uploads an object count times at once. The channel gets the status of each
// upload when it ends.
func startUploads(lab *harness.Lab, client harness.S3Client, path string, count int) <-chan int {
	ended := make(chan int, count)
	var running sync.WaitGroup
	for range count {
		running.Go(func() { ended <- send(lab, client, http.MethodPut, path, "data") })
	}
	// An upload must not outlive the test, also if it fails before.
	lab.T.Cleanup(running.Wait)
	return ended
}

// waitUploads returns the statuses of all uploads. Each ends at the latest with the timeout
// of the client.
func waitUploads(lab *harness.Lab, ended <-chan int) statuses {
	lab.T.Helper()
	var all statuses
	for range cap(ended) {
		all = append(all, <-ended)
	}
	lab.T.Logf("the statuses of the uploads: %v", all)
	return all
}

func requireStatus(t *testing.T, got, want int) {
	t.Helper()
	if got != want {
		t.Fatalf("condition not established: the request has the status %d, want %d", got, want)
	}
}

func requireNoneEnded(t *testing.T, ended int) {
	t.Helper()
	if ended != 0 {
		t.Fatalf("condition not established: %d uploads ended during the pause", ended)
	}
}

func requireAllSucceeded(t *testing.T, uploads statuses, next int) {
	t.Helper()
	if !uploads.all(http.StatusOK) || next != http.StatusOK {
		t.Fatalf("control not established: uploads %v, next request %d", uploads, next)
	}
}
