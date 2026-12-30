package opa_authorization_bucket_request_crash_test

import "testing"

const crash = "*** Caught signal (Segmentation fault) **\n in thread ffff thread_name:radosgw\n"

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

func TestWasAsked(t *testing.T) {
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
		if got := wasAsked(log, c.method, c.uri); got != c.want {
			t.Errorf("%s %s: %t", c.method, c.uri, got)
		}
	}
}

func TestJudge(t *testing.T) {
	lost, ok := reply{Lost: true}, reply{Status: 200}
	crashed, up := gateway{Crash: crash}, gateway{Running: true, Asked: true}
	for name, c := range map[string]struct {
		list, create          reply
		gateway               gateway
		reproduced, wantError bool
	}{
		"the list crashed it":           {lost, lost, crashed, true, false},
		"the creation crashed it":       {ok, lost, crashed, true, false},
		"both succeeded":                {ok, ok, up, false, false},
		"OPA was not asked":             {ok, ok, gateway{Running: true}, false, true},
		"only the connection was lost":  {lost, lost, up, false, true},
		"another signal":                {lost, lost, gateway{Crash: "*** Caught signal (Aborted) **\n"}, false, true},
		"the gateway stopped otherwise": {lost, lost, gateway{}, false, true},
		"it crashed after the answers":  {ok, ok, crashed, false, true},
		"the creation was refused":      {ok, reply{Status: 403, Code: "AccessDenied"}, up, false, true},
	} {
		symptoms, err := judge(c.list, c.create, c.gateway)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
