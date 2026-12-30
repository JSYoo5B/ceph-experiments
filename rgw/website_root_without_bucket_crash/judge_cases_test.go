package website_root_without_bucket_crash_test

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

func TestJudge(t *testing.T) {
	lost, missing := reply{Lost: true}, reply{Status: 404}
	crashed, up := gateway{Crash: crash}, gateway{Running: true}
	for name, c := range map[string]struct {
		root                  reply
		gateway               gateway
		index                 reply
		reproduced, wantError bool
	}{
		"the gateway crashed":           {lost, crashed, lost, true, false},
		"no such bucket":                {missing, up, served, false, false},
		"only the connection was lost":  {lost, up, served, false, true},
		"another signal":                {lost, gateway{Crash: "*** Caught signal (Aborted) **\n"}, lost, false, true},
		"the gateway stopped otherwise": {lost, gateway{}, lost, false, true},
		"it crashed but still serves":   {lost, crashed, served, false, true},
		"the website is gone":           {missing, up, missing, false, true},
		"a server error":                {reply{Status: 500}, up, served, false, true},
		"it was answered":               {reply{Status: 200}, up, served, false, true},
	} {
		symptoms, err := judge(c.root, c.gateway, c.index)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
