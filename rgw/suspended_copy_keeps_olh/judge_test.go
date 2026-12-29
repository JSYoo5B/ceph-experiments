package suspended_copy_keeps_olh_test

import (
	"fmt"
	"net/http"
)

// reply is the answer to a request, or Lost if the connection ended before the
// whole answer arrived.
type reply struct {
	Status int
	Body   string
	Lost   bool
}

func (r reply) hasData() bool { return r == reply{Status: http.StatusOK, Body: data} }

// judge returns the symptom that the copy in the bucket with suspended
// versioning cannot be read after its source was deleted: it does not exist, it
// is empty, or the request ends the gateway. control is the copy without
// versioning, which must have its data.
func judge(control, copied reply, running bool) ([]string, error) {
	switch {
	case !control.hasData():
		return nil, fmt.Errorf("control not established: the copy without versioning: %+v", control)
	case copied.Lost && !running:
		return []string{"the gateway ended when the copy was read"}, nil
	case !running:
		return nil, fmt.Errorf("the gateway ended after its answer: %+v", copied)
	case copied.Status == http.StatusNotFound && !copied.Lost:
		return []string{"the copy is gone with its source"}, nil
	case copied == reply{Status: http.StatusOK}:
		return []string{"the copy is empty after its source was deleted"}, nil
	case !copied.hasData():
		return nil, fmt.Errorf("the copy failed in another way: %+v", copied)
	}
	return nil, nil
}
