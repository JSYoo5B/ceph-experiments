package post_object_policy_crash_test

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
	lost, uploaded := reply{Lost: true}, reply{Status: 204}
	crashed, up := gateway{Crash: crash}, gateway{Running: true}
	for name, c := range map[string]struct {
		upload                reply
		gateway               gateway
		object                reply
		reproduced, wantError bool
	}{
		"the gateway crashed":           {lost, crashed, lost, true, false},
		"the object was stored":         {uploaded, up, stored, false, false},
		"only the connection was lost":  {lost, up, stored, false, true},
		"another signal":                {lost, gateway{Crash: "*** Caught signal (Aborted) **\n"}, lost, false, true},
		"the gateway stopped otherwise": {lost, gateway{}, lost, false, true},
		"it crashed but still serves":   {lost, crashed, stored, false, true},
		"the upload was refused":        {reply{Status: 403}, up, reply{Status: 404}, false, true},
		"the object is missing":         {uploaded, up, reply{Status: 404}, false, true},
		"the object has other bytes":    {uploaded, up, reply{Status: 200, Body: "x"}, false, true},
	} {
		symptoms, err := judge(c.upload, c.gateway, c.object)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
