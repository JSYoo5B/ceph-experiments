package repeer_optimized_ec_pg_aborts_mon

import (
	"strings"
	"testing"
)

func TestCrashReport(t *testing.T) {
	report := "*** Caught signal (Aborted) **\n in thread 7f thread_name:ms_dispatch\n 5: (OSDMap::pgtemp_undo_primaryfirst(pg_pool_t const&)"
	if got := crashReport("debug 1\n" + report); got != report {
		t.Errorf("got %q", got)
	}
	if got := crashReport("debug pgtemp_undo_primaryfirst"); got != "" {
		t.Errorf("got %q without an abort", got)
	}
	if got := crashReport(report + strings.Repeat("x", 1<<16)); len(got) != 4096 {
		t.Errorf("got %d bytes", len(got))
	}
}
