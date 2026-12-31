package limited_client_aborts_mon_when_default_fs_hidden

import "testing"

func TestUncaughtException(t *testing.T) {
	const log = "started\nterminate called after throwing an instance of 'std::out_of_range'\n  what():  map::at\n*** Caught signal (Aborted) **\n"
	if got := uncaughtException(log); got != missingKey {
		t.Errorf("got %q, want %q", got, missingKey)
	}
	if got := uncaughtException("started\n"); got != "" {
		t.Errorf("got %q without an exception", got)
	}
}
