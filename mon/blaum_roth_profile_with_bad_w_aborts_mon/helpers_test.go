package blaum_roth_profile_with_bad_w_aborts_mon

import "testing"

func TestUncaughtException(t *testing.T) {
	const log = "started\nterminate called after throwing an instance of 'std::invalid_argument'\n  what():  stoi\n*** Caught signal (Aborted) **\n"
	if got := uncaughtException(log); got != notNumber {
		t.Errorf("got %q, want %q", got, notNumber)
	}
	if got := uncaughtException("started\n"); got != "" {
		t.Errorf("got %q without an exception", got)
	}
}
