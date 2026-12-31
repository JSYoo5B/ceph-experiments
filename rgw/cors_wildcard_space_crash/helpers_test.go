package cors_wildcard_space_crash

import "testing"

const crash = "*** Caught signal (Segmentation fault) **\n in thread ffff thread_name:radosgw\n"

func TestStoredOrigin(t *testing.T) {
	for document, want := range map[string]string{
		"<CORSConfiguration><CORSRule><AllowedOrigin>* </AllowedOrigin></CORSRule></CORSConfiguration>": "* ",
		"<CORSConfiguration></CORSConfiguration>":                                                       "",
		"no document": "",
	} {
		if got := storedOrigin([]byte(document)); got != want {
			t.Errorf("%s: got %q, want %q", document, got, want)
		}
	}
}

func TestCrashReport(t *testing.T) {
	for log, want := range map[string]string{
		"started\n" + crash + " NOTE: a copy of the executable is needed\n": crash,
		"started": "",
	} {
		if got := crashReport(log); got != want {
			t.Errorf("%q: got %q, want %q", log, got, want)
		}
	}
}
