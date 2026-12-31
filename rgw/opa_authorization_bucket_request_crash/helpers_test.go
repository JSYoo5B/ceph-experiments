package opa_authorization_bucket_request_crash

import "testing"

func TestCrashReport(t *testing.T) {
	const segfault = "*** Caught signal (Segmentation fault) **\n in thread ffff thread_name:radosgw\n"
	const abort = "*** Caught signal (Aborted) **\n"
	for log, want := range map[string]struct {
		report     string
		segfaulted bool
	}{
		"started\n" + segfault + " NOTE: a copy of the executable is needed\n": {segfault, true},
		"started\n" + abort: {abort, false},
		"started":           {"", false},
	} {
		got := gateway{Crash: crashReport(log)}
		if got.Crash != want.report || got.segfaulted() != want.segfaulted {
			t.Errorf("%q: got %q, segmentation fault %t", log, got.Crash, got.segfaulted())
		}
	}
}

func TestHasRequest(t *testing.T) {
	log := `{"method": "GET", "uri": "/tc-opa/object"}` + "\n" + `{"method": "PUT", "uri": "/tc-opa-new"}` + "\n"
	for _, c := range []struct {
		method, uri string
		want        bool
	}{
		{"GET", "/tc-opa/object", true},
		{"PUT", "/tc-opa-new", true},
		{"PUT", "/tc-opa/object", false},
		{"GET", "/", false},
	} {
		if got := hasRequest(log, c.method, c.uri); got != c.want {
			t.Errorf("%s %s: %t", c.method, c.uri, got)
		}
	}
}
