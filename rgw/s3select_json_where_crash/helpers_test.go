package s3select_json_where_crash

import (
	"strings"
	"testing"
)

const report = "*** Caught signal (Aborted) **\n in thread ffff thread_name:radosgw\n\n 1: abort()\n 2: (" + fromClause + "s3selectEngine::s3select*)+0x78f) [0x55febe506d1f]\n"

func TestCrashReport(t *testing.T) {
	for log, want := range map[string]string{
		"start\n" + report + " NOTE: a copy of the executable is needed\n": report,
		"start\n": "",
	} {
		if got := crashReport(log); got != want {
			t.Errorf("%q: got %q", log, got)
		}
	}
}

func TestCrashedInFromClause(t *testing.T) {
	for name, c := range map[string]struct {
		gateway gateway
		want    bool
	}{
		"an abort":             {gateway{Crash: report}, true},
		"a segmentation fault": {gateway{Crash: strings.Replace(report, "Aborted", "Segmentation fault", 1)}, true},
		"another signal":       {gateway{Crash: strings.Replace(report, "Aborted", "Bus error", 1)}, false},
		"another function":     {gateway{Crash: strings.Replace(report, fromClause, "s3selectEngine::s3select::parse_query(", 1)}, false},
		"no report":            {gateway{}, false},
		"it still runs":        {gateway{Running: true, Crash: report}, false},
	} {
		if got := c.gateway.crashedInFromClause(); got != c.want {
			t.Errorf("%s: got %t", name, got)
		}
	}
}
