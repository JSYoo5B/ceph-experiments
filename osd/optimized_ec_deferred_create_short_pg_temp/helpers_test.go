package optimized_ec_deferred_create_short_pg_temp

import "testing"

func TestDaemons(t *testing.T) {
	up, down := daemon{Running: true}, daemon{Crash: "__n < this->size()' failed.", InMapping: true}
	for name, c := range map[string]struct {
		daemons         map[string]daemon
		aborted, allRun bool
	}{
		"all run":                  {map[string]daemon{"mon.a": up, "osd.0": up}, false, true},
		"one aborts":               {map[string]daemon{"mon.a": down, "osd.0": up}, true, false},
		"another assertion fails":  {map[string]daemon{"mon.a": {Crash: "r == 0)"}, "osd.0": up}, false, false},
		"one ends without any":     {map[string]daemon{"mon.a": {}, "osd.0": up}, false, false},
		"one ends for each reason": {map[string]daemon{"mon.a": down, "osd.0": {}}, false, false},
	} {
		if abortedInMapping(c.daemons) != c.aborted || allRun(c.daemons) != c.allRun {
			t.Errorf("%s: aborted %t, all run %t", name, abortedInMapping(c.daemons), allRun(c.daemons))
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
	if got := countWithheld(log, 4); got != 2 {
		t.Errorf("got %d withheld groups, want 2", got)
	}
}
