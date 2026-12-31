package persistent_topic_queue_shared_by_tenants

import (
	"context"
	_ "embed"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	// received is the log of the endpoint in the client container.
	received = "/tmp/events.log"
	// eventTimeout is the time that events get to arrive. The gateway looks for new
	// queues every 30 seconds.
	eventTimeout = 2 * time.Minute
)

// recordEventsProgram is the endpoint. It appends the key of the object of each event to a
// file.
//
//go:embed record_events.py
var recordEventsProgram []byte

// startEndpoint starts the endpoint in the client container and returns its URL. A second
// start continues its log.
func startEndpoint(lab *harness.Lab) string {
	lab.T.Helper()
	if err := lab.Client.CopyToContainer(lab.Ctx, recordEventsProgram, "/tmp/record_events.py", 0o644); err != nil {
		lab.T.Fatal(err)
	}
	lab.Exec("sh", "-c", "nohup python3 /tmp/record_events.py "+received+" >/tmp/endpoint.out 2>&1 & echo $! > /tmp/endpoint.pid")
	_, err := harness.Poll(lab.Ctx, time.Minute, 10*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.Client, "curl", "-s", "-o", "/dev/null", "http://127.0.0.1:8181")
		return string(out), code == 0, err
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the endpoint: %v", err)
	}
	return "http://" + strings.Fields(lab.Exec("hostname", "-i"))[0] + ":8181"
}

func stopEndpoint(lab *harness.Lab) {
	lab.T.Helper()
	lab.Exec("sh", "-c", "kill $(cat /tmp/endpoint.pid)")
}

// waitForEvents waits for the events of the objects and tells which arrived.
func waitForEvents(lab *harness.Lab, keys ...string) map[string]bool {
	lab.T.Helper()
	arrived := map[string]bool{}
	for start := time.Now(); time.Since(start) < eventTimeout && len(arrived) < len(keys); time.Sleep(time.Second) {
		log := receivedKeys(lab)
		for _, key := range keys {
			if slices.Contains(log, key) {
				arrived[key] = true
			}
		}
	}
	lab.T.Logf("of the events %q, these arrived: %v", keys, arrived)
	return arrived
}

func receivedKeys(lab *harness.Lab) []string {
	lab.T.Helper()
	return strings.Fields(lab.Exec("cat", received))
}

func requireArrived(t *testing.T, arrived map[string]bool) {
	t.Helper()
	if len(arrived) != 2 {
		t.Fatalf("condition not established: only these first events of both tenants arrived: %v", arrived)
	}
}

// requireWaiting requires that the event of the object has not arrived.
func requireWaiting(lab *harness.Lab, key string) {
	lab.T.Helper()
	if slices.Contains(receivedKeys(lab), key) {
		lab.T.Fatal("condition not established: the event does not wait")
	}
}

// outcome is what became of the events of tenant two: whether the one arrived that waited
// during the deletion, the answer to an upload after it, and whether the event of this
// upload arrived.
type outcome struct {
	Queued      bool
	LaterUpload answer
	Later       bool
}

func requireOutcome(t *testing.T, got, want outcome) {
	t.Helper()
	if got != want {
		t.Fatalf("control not established: topics with different names: %+v, want %+v", got, want)
	}
}
