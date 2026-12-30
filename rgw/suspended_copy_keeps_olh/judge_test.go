package suspended_copy_keeps_olh_test

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
)

// reply is the answer to a request, or Lost if the connection ended before the
// whole answer arrived.
type reply struct {
	Status int
	Body   string
	Lost   bool
}

// gateway is what the gateway showed after the last request. Crash is the end of its log
// if it aborted while it served a request.
type gateway struct {
	Running bool
	Crash   string
}

// decodeError is the exception that nobody catches in 17.2.7. The libraries of a release
// can have another version in the name.
var decodeError = regexp.MustCompile(`terminate called after throwing an instance of 'ceph::buffer::\w+::end_of_buffer'`)

// crashInRequest returns the log after the last finished request up to the report of the
// signal that ended the gateway. It is empty if there is no such report, or if no request
// had started by then.
func crashInRequest(log string) string {
	log, _, crashed := strings.Cut(log, "*** Caught signal (Aborted) **")
	log = log[strings.LastIndex(log, "====== req done")+1:]
	if !crashed || !strings.Contains(log, "====== starting new request") {
		return ""
	}
	return log
}

func (r reply) hasData() bool { return r == reply{Status: http.StatusOK, Body: data} }

// judge returns the symptom that the copy in the bucket with suspended
// versioning cannot be read after its source was deleted: it does not exist, it
// is empty, or the request aborts the gateway. control is the copy without
// versioning, which must have its data.
func judge(control, copied reply, g gateway) ([]string, error) {
	switch {
	case !control.hasData():
		return nil, fmt.Errorf("control not established: the copy without versioning: %+v", control)
	case copied.Lost && !g.Running && decodeError.MatchString(g.Crash):
		return []string{"the gateway aborted on the attributes of the copy when it was read"}, nil
	case !g.Running:
		return nil, fmt.Errorf("the gateway ended in another way: %+v, %+v", copied, g)
	case copied.Status == http.StatusNotFound && !copied.Lost:
		return []string{"the copy is gone with its source"}, nil
	case copied == reply{Status: http.StatusOK}:
		return []string{"the copy is empty after its source was deleted"}, nil
	case !copied.hasData():
		return nil, fmt.Errorf("the copy failed in another way: %+v", copied)
	}
	return nil, nil
}
