package cors_wildcard_space_crash_test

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

func TestJudge(t *testing.T) {
	lost, ok, refused := reply{Lost: true}, reply{Status: 200}, reply{Status: 403}
	crashed, up := gateway{Crash: crash}, gateway{Running: true}
	for name, c := range map[string]struct {
		preflight             reply
		gateway               gateway
		get                   reply
		reproduced, wantError bool
	}{
		"the gateway crashed":           {lost, crashed, lost, true, false},
		"the gateway aborted":           {lost, gateway{Crash: "*** Caught signal (Aborted) **\n"}, lost, true, false},
		"the preflight was refused":     {refused, up, ok, false, false},
		"the preflight was allowed":     {ok, up, ok, false, false},
		"only the connection was lost":  {lost, up, ok, false, true},
		"another signal":                {lost, gateway{Crash: "*** Caught signal (Terminated) **\n"}, lost, false, true},
		"the gateway stopped otherwise": {lost, gateway{}, lost, false, true},
		"it crashed but still serves":   {lost, crashed, ok, false, true},
		"it no longer serves":           {refused, up, lost, false, true},
		"another answer":                {reply{Status: 500}, up, ok, false, true},
	} {
		symptoms, err := judge(c.preflight, c.gateway, c.get)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
