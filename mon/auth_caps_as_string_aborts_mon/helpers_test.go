package auth_caps_as_string_aborts_mon

import "testing"

func TestAbortCause(t *testing.T) {
	const thrown = "terminate called after throwing an instance of '" + badType + "'\n  what():  bad or missing field 'caps'\n"
	const signal = "*** Caught signal (Aborted) **\n in thread ffff thread_name:ms_dispatch\n"
	for log, want := range map[string]string{
		thrown + signal: badType,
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
