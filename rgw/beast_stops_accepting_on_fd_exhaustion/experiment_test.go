package beast_stops_accepting_on_fd_exhaustion

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestAcceptAfterFlood sends a request to a gateway that once had no file descriptor for a
// connection, but has free ones again.
func TestAcceptAfterFlood(t *testing.T) {
	// Given a gateway that answers, and whose limit is only 64 file descriptors above what
	// it has open.
	lab := harness.Start(t)
	requireAnswer(t, get(lab))
	limit := limitDescriptors(lab, 64)

	// When 200 idle connections come, more than it can accept, and all are closed again
	// after five seconds.
	open := openIdleConnections(lab, 200)
	requireLimitReached(lab, open, limit)
	got := get(lab)
	requireRunning(lab)

	// Then the gateway answers the next request. The defect is reproduced if it does not
	// even accept the connection in 30 seconds.
	switch {
	case got.notAccepted():
		lab.Reproduced("the gateway accepts no connection after the flood")
	case got.Status == http.StatusOK:
		lab.NotReproduced()
	default:
		t.Fatalf("the gateway neither left the connection nor answered the request: %s", got)
	}
}
