package lc_max_worker_above_ten_aborts_test

import (
	"fmt"
	"strings"
)

// gateway is what the gateway showed after its start.
type gateway struct {
	Running bool
	// Workers is the answer of the running gateway about rgw_lc_max_worker.
	Workers string
	// Assertion is the first failed assertion in the log, if it has one.
	Assertion string
}

// serves reports whether the gateway runs with the number of workers.
func (g gateway) serves(workers string) bool {
	return g.Running && g.Assertion == "" && strings.Contains(g.Workers, `"`+workers+`"`)
}

// failedAssertion returns the function and the condition of the first failed
// assertion in the log of a daemon. It is empty without one.
func failedAssertion(log string) string {
	lines := strings.Split(log, "\n")
	for i, line := range lines {
		if _, condition, found := strings.Cut(line, "FAILED ceph_assert("); found {
			function := ""
			if i > 0 {
				_, function, _ = strings.Cut(lines[i-1], "In function '")
				function, _, _ = strings.Cut(function, "'")
			}
			return function + ": " + strings.TrimSuffix(strings.TrimSpace(condition), ")")
		}
	}
	return ""
}

// judge returns the symptom that the gateway aborted on the length of the name
// of a thread. Without it the gateway must run with eleven workers.
func judge(g gateway) ([]string, error) {
	switch {
	case !g.Running && strings.Contains(g.Assertion, "Thread::create") && strings.Contains(g.Assertion, "strlen(name)"):
		return []string{"radosgw aborted at its start"}, nil
	case !g.serves("11"):
		return nil, fmt.Errorf("the gateway neither aborted on the name of a thread nor runs with eleven workers: %+v", g)
	}
	return nil, nil
}
