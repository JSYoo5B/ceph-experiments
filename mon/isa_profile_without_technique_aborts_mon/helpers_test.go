package isa_profile_without_technique_aborts_mon

import "testing"

func TestCrashReport(t *testing.T) {
	const log = "started\n*** Caught signal (Aborted) **\n 1: (" + createCoder + "(...)+0x1)\n NOTE: a copy of the executable\n"
	if got, want := crashReport(log), "(Aborted) **\n 1: ("+createCoder+"(...)+0x1)"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := crashReport("started\n"); got != "" {
		t.Errorf("got %q without a crash", got)
	}
}
