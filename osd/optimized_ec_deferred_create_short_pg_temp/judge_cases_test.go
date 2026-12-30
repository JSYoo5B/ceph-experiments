package optimized_ec_deferred_create_short_pg_temp_test

import "testing"

func TestJudge(t *testing.T) {
	running := map[string]daemon{"mon.a": {Running: true}, "osd.0": {Running: true}}
	crashed := func(crash string, inMapping bool) map[string]daemon {
		return map[string]daemon{"mon.a": {Crash: crash, InMapping: inMapping}, "osd.0": {Running: true}}
	}
	good := outcome{12, groups, running}
	for name, c := range map[string]struct {
		plain, optimized outcome
		symptom, failure bool
	}{
		"a daemon aborts":           {good, outcome{12, 0, crashed("__n < this->size()' failed.", true)}, true, false},
		"all groups are active":     {good, good, false, false},
		"another assertion fails":   {good, outcome{12, 0, crashed("r == 0)", false)}, false, true},
		"a daemon ends without one": {good, outcome{12, 0, crashed("", false)}, false, true},
		"groups stay inactive":      {good, outcome{12, 3, running}, false, true},
		"nothing is withheld":       {good, outcome{0, groups, running}, false, true},
		"the control is not held":   {outcome{0, groups, running}, good, false, true},
		"the control is not active": {outcome{12, 3, running}, good, false, true},
		"the control ends a daemon": {outcome{12, 0, crashed("__n < this->size()' failed.", true)}, good, false, true},
	} {
		symptoms, err := judge(c.plain, c.optimized)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}

func TestLogs(t *testing.T) {
	const failed = "/usr/include/c++/11/bits/stl_vector.h:1063: Assertion '__n < this->size()' failed.\n"
	const abort = "*** Caught signal (Aborted) **\n 4: abort()\n"
	const frame = " 6: (OSDMap::pgtemp_undo_primaryfirst(pg_pool_t const&, pg_t) const+0x267)\n"
	for log, want := range map[string]daemon{
		failed + abort + frame:                 {Crash: "__n < this->size()' failed.", InMapping: true},
		failed + abort:                         {Crash: "__n < this->size()' failed."},
		"FAILED ceph_assert(r == 0)\n" + abort: {Crash: "r == 0)"},
		failed + frame:                         {},
		abort + frame:                          {},
	} {
		if got := crashReport(log); got != want {
			t.Errorf("%q: got %+v, want %+v", log, got, want)
		}
	}
	const log = `maybe_wait_for_max_pg withhold creation of pg 4.as2: 48 >= 24
maybe_wait_for_max_pg withhold creation of pg 4.as2: 48 >= 24
maybe_wait_for_max_pg withhold creation of pg 4.1s0: 48 >= 24
maybe_wait_for_max_pg withhold creation of pg 14.3s0: 48 >= 24`
	if got := withheld(log, 4); got != 2 {
		t.Errorf("got %d withheld groups, want 2", got)
	}
}
