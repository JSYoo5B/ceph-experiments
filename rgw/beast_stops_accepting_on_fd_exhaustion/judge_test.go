package beast_stops_accepting_on_fd_exhaustion_test

import (
	"fmt"
	"net/http"
	"strings"
)

// answer is the result of a GET: the status, or the error without an answer.
type answer struct {
	Status int
	Error  string
	// Accepted reports whether the gateway had accepted the connection when the
	// time for the answer was over. It is nil after another error, or if the
	// connection was gone.
	Accepted *bool
}

// notAccepted reports whether the GET waited the whole time on a connection that
// the gateway did not accept.
func (a answer) notAccepted() bool {
	return a.Error == "timeout" && a.Accepted != nil && !*a.Accepted
}

func (a answer) String() string {
	accepted := "unknown"
	if a.Accepted != nil {
		accepted = fmt.Sprint(*a.Accepted)
	}
	return fmt.Sprintf("status %d, error %q, accepted %s", a.Status, a.Error, accepted)
}

// report is what the program in the container of the gateway saw.
type report struct {
	// Before and After are the results of a GET before the flood and after it.
	Before, After answer
	// Limit is the number of file descriptors that the gateway may have. Idle,
	// Flood and Closed are the numbers it had before the flood, in it and after
	// it.
	Limit, Idle, Flood, Closed int
}

// gateway is the state of the gateway after the flood. Refusals counts the
// connections for which its log says that it had no file descriptor.
type gateway struct {
	Running  bool
	Refusals int
}

func countRefusals(log string) int {
	return strings.Count(log, "accept failed: Too many open files")
}

// judge returns the symptom that the gateway runs and has free descriptors, but
// does not accept a connection. Without it the GET after the flood must succeed. The flood
// must have used up the descriptors.
func judge(r report, g gateway) ([]string, error) {
	switch {
	case r.Before.Status != http.StatusOK:
		return nil, fmt.Errorf("control not established: the GET before the flood: %+v", r)
	case g.Refusals == 0 || r.Flood < r.Limit || r.Closed >= r.Limit:
		return nil, fmt.Errorf("condition not established: the flood did not use up the descriptors for a while: %+v, %+v", r, g)
	case !g.Running:
		return nil, fmt.Errorf("the gateway ended: %+v", r)
	case r.After.notAccepted():
		return []string{"the gateway accepts no connection after the flood"}, nil
	case r.After.Status != http.StatusOK:
		return nil, fmt.Errorf("the GET after the flood: %+v", r)
	}
	return nil, nil
}
