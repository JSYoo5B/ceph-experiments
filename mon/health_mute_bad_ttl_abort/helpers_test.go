package health_mute_bad_ttl_abort

import "testing"

func TestAbortCause(t *testing.T) {
	const thrown = "terminate called after throwing an instance of 'std::invalid_argument'\n  what():  unrecognized unit 'zz'\n"
	const signal = "*** Caught signal (Aborted) **\n in thread ffff thread_name:ms_dispatch\n"
	for log, want := range map[string]string{
		thrown + signal: "std::invalid_argument",
		thrown:          "",
		signal:          "",
		signal + thrown: "",
		"":              "",
	} {
		if got := abortCause(log); got != want {
			t.Errorf("%q: got %q, want %q", log, got, want)
		}
	}
}
