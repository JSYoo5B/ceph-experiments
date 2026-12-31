package anonymous_topic_operations_allowed

import (
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type topicCase struct {
	topic  string
	signed bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestCreateTopic creates a notification topic with and without a signature.
func TestCreateTopic(t *testing.T) {
	// The cases share the cluster: each has a topic of its own, and none changes the
	// cluster.
	lab := harness.Start(t)
	for name, c := range map[string]topicCase{
		"signed by a user": {
			topic: "tc-signed", signed: true,
			reproducesOnAffected: false,
		},
		"without a signature": {
			topic: "tc-anonymous", signed: false,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testCreateTopic(lab.In(t), c) })
	}
}

func testCreateTopic(lab *harness.Lab, c topicCase) {
	// Given a request for a topic whose notifications go to an endpoint that the client
	// has chosen. Nothing listens there, because nothing is published.
	request, form := newCreateTopic(lab, c.topic, "http://127.0.0.1:9")

	// When a client sends it, signed by the user of the gateway or not signed at all.
	if c.signed {
		harness.S3Sign(request, lab.S3, form, time.Now().UTC(), "sns")
	}
	got := send(lab, request)
	listed := userSeesTopic(lab, c.topic)

	// Then only a user can create a topic. The defect is reproduced if the unsigned request
	// has created one, and not reproduced if the gateway has refused it.
	if !c.reproducesOnAffected {
		requireCreated(lab.T, got, listed)
		return
	}
	switch {
	case got.Status == http.StatusOK && got.hasTopic() && listed:
		lab.Reproduced("an unsigned request created a topic")
	case got.isClientError() && !listed:
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the request neither created a topic nor was refused: %+v, listed %t", got, listed)
	}
}
