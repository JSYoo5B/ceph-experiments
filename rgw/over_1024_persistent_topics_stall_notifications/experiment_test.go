package over_1024_persistent_topics_stall_notifications

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type topicsCase struct {
	persistentTopics int
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestPersistentTopics uploads objects whose events go to a persistent topic and to one that is
// not persistent.
func TestPersistentTopics(t *testing.T) {
	for name, c := range map[string]topicsCase{
		"one persistent topic": {
			persistentTopics:     1,
			reproducesOnAffected: false,
		},
		"one more persistent topic than the gateway reads at once": {
			persistentTopics:     1025,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testPersistentTopics(t, c) })
	}
}

func testPersistentTopics(t *testing.T, c topicsCase) {
	// Given an endpoint that logs all events, a bucket with a persistent topic and one with a
	// topic that is not. There can be more persistent topics, which no bucket uses.
	lab := harness.Start(t)
	endpoint := startEndpoint(lab)
	createBucket(lab, "tc-persistent", createTopic(lab, "tc-persistent-0", endpoint, true))
	createBucket(lab, "tc-direct", createTopic(lab, "tc-direct", endpoint, false))
	for i := 1; i < c.persistentTopics; i++ {
		createTopic(lab, fmt.Sprintf("tc-persistent-%d", i), endpoint, true)
	}

	// When the gateway starts again, and an object is uploaded to each bucket. The events get
	// four minutes, because a new gateway waits up to 90 seconds for the locks of the old one.
	restartGateway(lab)
	upload(lab, "tc-persistent", "persistent-object")
	upload(lab, "tc-direct", "direct-object")
	events := waitForEvents(lab, 4*time.Minute, "persistent-object", "direct-object")

	// Then both events arrive. The defect is reproduced if the one of the persistent topic
	// does not, because the gateway reads the first 1024 topics again and again.
	requireEvent(t, events, "direct-object")
	if !c.reproducesOnAffected {
		requireEvent(t, events, "persistent-object")
		return
	}
	if slices.Contains(events, "persistent-object") {
		lab.NotReproduced()
	} else {
		lab.Reproduced("the event of a persistent topic is not delivered")
	}
}
