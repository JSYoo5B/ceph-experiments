package multidelete_notification_use_after_free

import (
	"fmt"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestDeleteObjectsNotified removes several objects with one DeleteObjects request from a
// bucket that sends an event for every removal.
func TestDeleteObjectsNotified(t *testing.T) {
	// Given a bucket whose removals go to two topics with an endpoint that answers after a
	// second. A single removal sends its two events, and DeleteObjects works in a bucket
	// without notifications.
	lab := harness.Start(t)
	startEndpoint(lab, time.Second)
	createBucket(lab, "/tc-notified")
	sendRemovalsTo(lab, "/tc-notified", createTopic(lab, "first"), createTopic(lab, "second"))
	upload(lab, "/tc-notified", "single", 1)
	removeObject(lab, "/tc-notified/single-0")
	requireEvents(t, waitEvents(lab, "single", 2), 2)
	createBucket(lab, "/tc-plain")
	upload(lab, "/tc-plain", "plain", 5)
	requireDeleted(t, deleteObjects(lab, "/tc-plain", "plain", 5), 5)

	// When DeleteObjects removes five objects, which makes ten events. It does this three
	// times or until the gateway ends, because freed memory can still have its old content.
	var rounds []round
	for i := range 3 {
		prefix := fmt.Sprintf("round-%d", i)
		upload(lab, "/tc-notified", prefix, 5)
		r := round{Answer: deleteObjects(lab, "/tc-notified", prefix, 5)}
		r.Events = waitEvents(lab, prefix, 10)
		r.Gateway = readGateway(lab)
		rounds = append(rounds, r)
		if !r.Gateway.Running {
			break
		}
	}

	// Then every request removes its objects, all events arrive, and the gateway goes on. The
	// defect is reproduced if a signal ends the gateway. Which signal it is and whether the
	// request got its answer depend on what is in the freed memory.
	last := rounds[len(rounds)-1].Gateway
	switch {
	case !last.Running && last.Crash != "":
		lab.Reproduced("the gateway crashed during or after DeleteObjects")
	case len(rounds) == 3 && allComplete(rounds, 5, 10):
		lab.NotReproduced()
	default:
		t.Fatalf("a request failed in another way: %+v", rounds)
	}
}
