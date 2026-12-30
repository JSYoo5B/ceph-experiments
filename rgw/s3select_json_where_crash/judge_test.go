package s3select_json_where_crash_test

import (
	"fmt"
	"net/http"
	"strings"
)

// reply is the answer to a request, or Lost if the connection ended before the
// whole answer arrived.
type reply struct {
	Status int
	Body   string
	Lost   bool
}

// hasData reports whether the answer to a query has the name in the object.
func (r reply) hasData() bool {
	return !r.Lost && r.Status == http.StatusOK && strings.Contains(r.Body, "raju")
}

// gateway is what the gateway showed after the query.
type gateway struct {
	Running bool
	// Crash is the report of the signal that ended the gateway, if its log has
	// one.
	Crash string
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

// fromClause is the function that reads the first part of the FROM clause.
const fromClause = "s3selectEngine::json_object::init_json_processor("

// crashedInFromClause reports whether report has a signal in this function.
// Reading the first element of an empty list is undefined, so the signal can be
// a segmentation fault or an abort.
func crashedInFromClause(report string) bool {
	return (strings.HasPrefix(report, "*** Caught signal (Segmentation fault) **") ||
		strings.HasPrefix(report, "*** Caught signal (Aborted) **")) &&
		strings.Contains(report, fromClause)
}

// judge returns the symptom that the query ended the gateway with a signal while
// it read the FROM clause. Without the symptom the query must have an
// answer, whether it is an error or not, and the GET of the object after it must
// succeed.
func judge(query reply, g gateway, get reply) ([]string, error) {
	switch {
	case query.Lost && !g.Running && get.Lost && crashedInFromClause(g.Crash):
		return []string{"the gateway crashed while it read the FROM clause, and the query got no complete answer"}, nil
	case query.Lost || !g.Running || g.Crash != "" || get.Status != http.StatusOK || get.Body != data:
		return nil, fmt.Errorf("the gateway failed in another way: %+v, %+v, GET %+v", query, g, get)
	case query.Status != http.StatusOK && query.Status != http.StatusBadRequest:
		return nil, fmt.Errorf("the query has an unexpected answer: %+v", query)
	}
	return nil, nil
}
