package multidelete_notification_use_after_free_test

import (
	"fmt"
	"net/http"
	"strings"
)

// reply is the answer to a request, or Lost if the connection ended before the
// whole answer arrived. Deleted is the number of objects that an answer to
// DeleteObjects reports as deleted.
type reply struct {
	Status  int
	Body    string
	Lost    bool
	Deleted int
}

// gateway is what the gateway showed after a request.
type gateway struct {
	Running bool
	// Crash is the report of the signal that ended the gateway, if its log has
	// one.
	Crash string
}

// round is one DeleteObjects request, the number of its events that reached the
// endpoint, and the gateway after it.
type round struct {
	Reply   reply
	Events  int
	Gateway gateway
}

// countEvents returns the number of events in the log of the endpoint about keys
// with prefix.
func countEvents(log, prefix string) int {
	n := 0
	for line := range strings.Lines(log) {
		if fields := strings.Fields(line); len(fields) == 2 && strings.HasPrefix(fields[1], prefix) {
			n++
		}
	}
	return n
}

// crashReport returns the report of the signal handler of the daemon with its
// backtrace. It is empty without one.
func crashReport(log string) string {
	_, report, found := strings.Cut(log, "*** Caught signal ")
	if !found {
		return ""
	}
	report, _, _ = strings.Cut(report, " NOTE: ")
	return "*** Caught signal " + report
}

// judge returns the symptom that the gateway ended with a signal after a
// request. Which signal it is depends on what the freed memory has, and so does
// the answer to the request. Without the symptom every round must have removed
// its objects and sent two events for each.
func judge(rounds []round) ([]string, error) {
	if len(rounds) == 0 {
		return nil, fmt.Errorf("there was no request")
	}
	last := rounds[len(rounds)-1]
	if !last.Gateway.Running && last.Gateway.Crash != "" {
		return []string{"the gateway crashed during or after DeleteObjects"}, nil
	}
	for i, r := range rounds {
		if r.Reply.Lost || r.Reply.Status != http.StatusOK || r.Reply.Deleted != objects || r.Events != 2*objects || !r.Gateway.Running || r.Gateway.Crash != "" {
			return nil, fmt.Errorf("round %d failed in another way: status %d, complete %t, %d objects deleted, %d events, %+v",
				i, r.Reply.Status, !r.Reply.Lost, r.Reply.Deleted, r.Events, r.Gateway)
		}
	}
	return nil, nil
}
