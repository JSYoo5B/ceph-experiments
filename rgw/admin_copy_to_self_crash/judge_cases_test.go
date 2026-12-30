package admin_copy_to_self_crash_test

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
	lost, refused := reply{Lost: true}, reply{Status: 400, Code: "InvalidRequest"}
	object := reply{Status: 200, Body: objectData}
	crashed, up := gateway{Crash: crash}, gateway{Running: true}
	for name, c := range map[string]struct {
		copied                reply
		gateway               gateway
		object                reply
		reproduced, wantError bool
	}{
		"the gateway crashed":           {lost, crashed, lost, true, false},
		"the copy was refused":          {refused, up, object, false, false},
		"the copy was made":             {reply{Status: 200}, up, object, false, false},
		"only the connection was lost":  {lost, up, object, false, true},
		"another signal":                {lost, gateway{Crash: "*** Caught signal (Aborted) **\n"}, lost, false, true},
		"the gateway stopped otherwise": {lost, gateway{}, lost, false, true},
		"it crashed but still serves":   {lost, crashed, object, false, true},
		"the object changed":            {reply{Status: 200}, up, reply{Status: 200, Body: "x"}, false, true},
		"the object is gone":            {refused, up, reply{Status: 404, Code: "NoSuchKey"}, false, true},
		"refused for another reason":    {reply{Status: 403, Code: "AccessDenied"}, up, object, false, true},
	} {
		symptoms, err := judge(c.copied, c.gateway, c.object)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
