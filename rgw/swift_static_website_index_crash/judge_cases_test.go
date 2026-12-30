package swift_static_website_index_crash_test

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
	lost, listing := reply{Lost: true}, reply{Status: 200, Body: "index.html\n"}
	crashed, up := gateway{Crash: crash}, gateway{Running: true}
	for name, c := range map[string]struct {
		site                  reply
		gateway               gateway
		object                reply
		reproduced, wantError bool
	}{
		"the gateway crashed":           {lost, crashed, lost, true, false},
		"the page was served":           {served, up, served, false, false},
		"only the connection was lost":  {lost, up, served, false, true},
		"another signal":                {lost, gateway{Crash: "*** Caught signal (Aborted) **\n"}, lost, false, true},
		"the gateway stopped otherwise": {lost, gateway{}, lost, false, true},
		"it crashed but still serves":   {lost, crashed, served, false, true},
		"it listed the container":       {listing, up, served, false, true},
		"it refused the request":        {reply{Status: 401}, up, served, false, true},
		"the page is gone":              {served, up, reply{Status: 404}, false, true},
	} {
		symptoms, err := judge(c.site, c.gateway, c.object)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
