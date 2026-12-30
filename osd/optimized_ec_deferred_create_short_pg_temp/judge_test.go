package optimized_ec_deferred_create_short_pg_temp_test

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// daemon is what a monitor or OSD showed. If it stopped with a failed assertion, Crash
// has it, and InMapping tells whether the abort was in the function that maps a
// temporary acting set.
type daemon struct {
	Running, InMapping bool
	Crash              string
}

// outcome has the number of groups that osd.0 withheld at first, those of the pool
// that were active and clean in the end, and the daemons.
type outcome struct {
	Withheld, Active int
	Daemons          map[string]daemon
}

// The log of a daemon that aborts, and the function in its backtrace that reads as many
// OSDs from a temporary acting set as the pool is wide.
const (
	aborted = "*** Caught signal (Aborted) **"
	mapping = "OSDMap::pgtemp_undo_primaryfirst("
)

var (
	assertion = regexp.MustCompile("(?:FAILED ceph_assert\\(|Assertion [`'])([^\n]*)")
	creation  = regexp.MustCompile(`withhold creation of pg (\d+)\.([0-9a-f]+)`)
)

// crashReport reads the log of a daemon that ended.
func crashReport(log string) daemon {
	m := assertion.FindStringSubmatch(log)
	_, backtrace, found := strings.Cut(log, aborted)
	if m == nil || !found {
		return daemon{}
	}
	return daemon{Crash: m[1], InMapping: strings.Contains(backtrace, mapping)}
}

// withheld counts the groups of the pool whose creation an OSD withheld.
func withheld(log string, pool int) int {
	ids := map[string]bool{}
	for _, m := range creation.FindAllStringSubmatch(log, -1) {
		if m[1] == fmt.Sprint(pool) {
			ids[m[2]] = true
		}
	}
	return len(ids)
}

// ended returns the names of the daemons that do not run.
func ended(daemons map[string]daemon) []string {
	var names []string
	for name, d := range daemons {
		if !d.Running {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// judge returns the symptom that daemons aborted when osd.0 resumed the creation in
// the optimized pool. Without the optimizations it must succeed on every version.
func judge(plain, optimized outcome) ([]string, error) {
	switch {
	case plain.Withheld == 0 || plain.Active != groups || len(ended(plain.Daemons)) > 0:
		return nil, fmt.Errorf("control not established: without the optimizations: %+v", plain)
	case optimized.Withheld == 0:
		return nil, fmt.Errorf("condition not established: osd.0 withheld no group of the optimized pool")
	}
	names := ended(optimized.Daemons)
	for _, name := range names {
		if d := optimized.Daemons[name]; !d.InMapping {
			return nil, fmt.Errorf("%s ended for another reason: %q", name, d.Crash)
		}
	}
	switch {
	case len(names) > 0:
		return []string{"daemons abort when an OSD resumes the creation of groups in an optimized EC pool"}, nil
	case optimized.Active != groups:
		return nil, fmt.Errorf("all daemons run, but only %d of %d groups are active", optimized.Active, groups)
	}
	return nil, nil
}
