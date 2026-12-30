package upload_part_copy_bad_source_abort_test

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
)

// reply is the answer to a request, or Lost if the connection ended without
// one.
type reply struct {
	Status int
	Code   string
	Body   []byte
	Lost   bool
}

// copied reports whether the reply is the object with data.
func (r reply) copied(data []byte) bool {
	return !r.Lost && r.Status == http.StatusOK && bytes.Equal(r.Body, data)
}

// gateway is what the gateway showed after the trigger.
type gateway struct {
	Running bool
	// Crash is the failed assertion and the report of the signal that ended the
	// gateway, if its log has them.
	Crash string
}

// emptyName is the failed assertion about the object name on the affected versions.
const emptyName = "RGWObjectCtx::set_atomic(const rgw_obj&): Assertion `!obj.empty()' failed."

// emptyNameAbort reports whether the gateway aborted on this assertion. The
// assertion is the first line of Crash, and the backtrace follows it.
func (g gateway) emptyNameAbort() bool {
	assertion, report, _ := strings.Cut(g.Crash, "\n")
	return strings.HasSuffix(assertion, emptyName) && strings.HasPrefix(report, "*** Caught signal (Aborted) **")
}

// crashReport returns the last assertion that failed in log and the report of
// the signal handler of the daemon after it. It is empty without both.
func crashReport(log string) string {
	before, report, found := strings.Cut(log, "*** Caught signal ")
	lines := strings.Split(before, "\n")
	for i := len(lines) - 1; found && i >= 0; i-- {
		if strings.Contains(lines[i], "Assertion") || strings.Contains(lines[i], "FAILED ceph_assert") {
			report, _, _ = strings.Cut(report, " NOTE: ")
			return lines[i] + "\n*** Caught signal " + report
		}
	}
	return ""
}

// judge returns the symptom that the copy of the part ended the gateway with a
// failed assertion about an empty object name. Without it target must be the
// completed object with data. In both cases source, a later read of the other
// object, shows whether the gateway still serves.
func judge(target reply, data []byte, g gateway, source reply) ([]string, error) {
	switch {
	case target.Lost && !g.Running && source.Lost && g.emptyNameAbort():
		return []string{"the gateway aborted on an empty object name and the request got no answer"}, nil
	case target.Lost || !g.Running || g.Crash != "" || !source.copied(data):
		return nil, fmt.Errorf("the gateway failed in another way: lost answer %t, %+v, next status %d", target.Lost, g, source.Status)
	case !target.copied(data):
		return nil, fmt.Errorf("the part was not copied: status %d %s", target.Status, target.Code)
	}
	return nil, nil
}
