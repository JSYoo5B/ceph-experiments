package persistent_topic_queue_shared_by_tenants

import (
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type topicCase struct {
	topicOne, topicTwo string
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestTopicOfAnotherTenant deletes the persistent topic of one tenant while another tenant
// also has one.
func TestTopicOfAnotherTenant(t *testing.T) {
	for name, c := range map[string]topicCase{
		"the topics have different names": {
			topicOne: "tc-one", topicTwo: "tc-two",
			reproducesOnAffected: false,
		},
		"the topics have the same name": {
			topicOne: "tc-shared", topicTwo: "tc-shared",
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testTopicDeletion(t, c) })
	}
}

func testTopicDeletion(t *testing.T, c topicCase) {
	// Given two tenants. Each has a persistent topic and a bucket that sends the events of
	// its uploads there. The events reach the endpoint of the topics.
	lab := harness.Start(t)
	one, two := createTenant(lab, "tcone"), createTenant(lab, "tctwo")
	endpoint := startEndpoint(lab)
	topicOne := createTopic(lab, one, c.topicOne, endpoint)
	topicTwo := createTopic(lab, two, c.topicTwo, endpoint)
	createNotifyingBucket(lab, one, "tc-first", topicOne)
	createNotifyingBucket(lab, two, "tc-second", topicTwo)
	requireStored(t, upload(lab, one, "tc-first", "first-before"))
	requireStored(t, upload(lab, two, "tc-second", "second-before"))
	requireArrived(t, waitForEvents(lab, "first-before", "second-before"))

	// When tenant one deletes its topic, while an event of tenant two waits for the
	// endpoint. The gateway has tried to deliver the event for five seconds and keeps it.
	// Tenant two uploads another object as soon as the endpoint is back.
	stopEndpoint(lab)
	requireStored(t, upload(lab, two, "tc-second", "second-queued"))
	time.Sleep(5 * time.Second)
	requireWaiting(lab, "second-queued")
	deleteTopic(lab, one, topicOne)
	startEndpoint(lab)
	later := upload(lab, two, "tc-second", "second-later")
	arrived := waitForEvents(lab, "second-queued", "second-later")

	// Then tenant two gets both events. The defect is reproduced if the queue of its topic is
	// gone with the other one: the event that waited is lost, and the gateway refuses the
	// later upload, because it cannot reserve room for its event.
	got := outcome{Queued: arrived["second-queued"], LaterUpload: later, Later: arrived["second-later"]}
	bothArrive := outcome{Queued: true, LaterUpload: answer{Status: http.StatusOK}, Later: true}
	queueIsGone := outcome{LaterUpload: answer{Status: http.StatusBadRequest, Code: "InvalidArgument"}}
	t.Logf("%+v", got)
	if !c.reproducesOnAffected {
		requireOutcome(t, got, bothArrive)
		return
	}
	switch got {
	case bothArrive:
		lab.NotReproduced()
	case queueIsGone:
		lab.Reproduced("the waiting event of the other tenant is lost, and its later upload is refused")
	default:
		t.Fatalf("tenant two has neither a queue of its own nor a removed one: %+v", got)
	}
}
