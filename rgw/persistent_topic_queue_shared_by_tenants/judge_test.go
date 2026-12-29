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

// judge returns the symptoms that the events of tenant two are lost.
func judge(o outcome) ([]string, error) {
	if o == intact {
		return nil, nil
	}
	var symptoms []string
	if !o.Queued {
		symptoms = append(symptoms, "the waiting event of the other tenant is lost")
	}
	switch {
	case o.LaterStatus != http.StatusOK && !o.Later:
		symptoms = append(symptoms, fmt.Sprintf("a later upload of the other tenant fails with status %d", o.LaterStatus))
	case o.LaterStatus != http.StatusOK:
		return nil, fmt.Errorf("an upload failed, but its event arrived: %+v", o)
	case !o.Later:
		symptoms = append(symptoms, "the event of a later upload of the other tenant is lost")
	}
	return symptoms, nil
}
