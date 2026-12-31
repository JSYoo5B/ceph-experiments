package limited_client_aborts_mon_when_default_fs_hidden

import "testing"

func TestCrashReport(t *testing.T) {
	const functions = "(Aborted) **\n 9: (" + missingKey + "(char const*)+0x41)\n 10: (" + lookup + "(...)+0x1)"
	got := crashReport("started\n*** Caught signal " + functions + "\n NOTE: a copy of the executable\n")
	if got != functions {
		t.Errorf("got %q, want %q", got, functions)
	}
	if !(monitor{Crash: got}).abortedOnLookup() || (monitor{Crash: "(Aborted) **\n 9: (" + lookup + "(...)+0x1)"}).abortedOnLookup() {
		t.Error("does not tell a failed lookup from another crash")
	}
	if got := crashReport("started\n"); got != "" {
		t.Errorf("got %q without a crash", got)
	}
}
