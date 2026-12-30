package persistent_topic_queue_shared_by_tenants_test

import (
	"fmt"
	"net/http"
)

// outcome is what became of the events of tenant two. Queued reports whether the
// event arrived that waited during the deletion, and Later whether that of an
// upload after it did. The status and the code are the answer to this upload.
type outcome struct {
	Queued      bool
	LaterStatus int
	LaterCode   string
	Later       bool
}

var intact = outcome{Queued: true, LaterStatus: http.StatusOK, Later: true}

// removed is the outcome without the queue. The gateway reserves room for the event of the
// later upload, gets EINVAL for the removed queue and refuses the upload.
var removed = outcome{LaterStatus: http.StatusBadRequest, LaterCode: "InvalidArgument"}

// judge returns the symptoms that the queue of tenant two is gone.
func judge(o outcome) ([]string, error) {
	switch o {
	case intact:
		return nil, nil
	case removed:
		return []string{"the waiting event of the other tenant is lost", "a later upload of the other tenant is refused"}, nil
	}
	return nil, fmt.Errorf("neither a queue of its own nor a removed one: %+v", o)
}
