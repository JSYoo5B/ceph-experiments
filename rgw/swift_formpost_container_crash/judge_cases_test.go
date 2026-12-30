package swift_formpost_container_crash_test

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
	lost, created := reply{Lost: true}, reply{Status: 201}
	missing, stored := reply{Status: 200, Body: "prefix-file\n"}, reply{Status: 200, Body: "file\nprefix-file\n"}
	crashed, up := gateway{Crash: crash}, gateway{Running: true}
	for name, c := range map[string]struct {
		form                  reply
		gateway               gateway
		list                  reply
		reproduced, wantError bool
	}{
		"the gateway crashed":           {lost, crashed, lost, true, false},
		"the file was uploaded":         {created, up, stored, false, false},
		"the form was refused":          {reply{Status: 401}, up, missing, false, false},
		"only the connection was lost":  {lost, up, missing, false, true},
		"another signal":                {lost, gateway{Crash: "*** Caught signal (Aborted) **\n"}, lost, false, true},
		"the gateway stopped otherwise": {lost, gateway{}, lost, false, true},
		"it crashed but still serves":   {lost, crashed, missing, false, true},
		"accepted without the file":     {created, up, missing, false, true},
		"refused with the file":         {reply{Status: 401}, up, stored, false, true},
		"a server error":                {reply{Status: 500}, up, missing, false, true},
	} {
		symptoms, err := judge(c.form, c.gateway, c.list)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
