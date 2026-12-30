package sts_assume_missing_role_by_admin_crashes_test

import "testing"

const crash = "*** Caught signal (Segmentation fault) **\n in thread ffff thread_name:radosgw\n 1: (frame)\n"

func TestCrashReport(t *testing.T) {
	for log, want := range map[string]string{
		"started\n" + crash + " NOTE: a copy of the executable is needed\n": crash,
		crash:     crash,
		"started": "",
		"":        "",
	} {
		if got := crashReport(log); got != want {
			t.Errorf("%q: got %q, want %q", log, got, want)
		}
	}
}

func TestJudge(t *testing.T) {
	lost, ok := reply{Lost: true}, reply{Status: 200}
	missing := reply{Status: 404, Code: "NoSuchEntity"}
	crashed, up := gateway{Crash: crash}, gateway{Running: true}
	for name, c := range map[string]struct {
		reply                 reply
		gateway               gateway
		next                  reply
		reproduced, wantError bool
	}{
		"the gateway crashed":           {lost, crashed, lost, true, false},
		"there is no such role":         {missing, up, ok, false, false},
		"only the connection was lost":  {lost, up, ok, false, true},
		"another signal":                {lost, gateway{Crash: "*** Caught signal (Aborted) **\n"}, lost, false, true},
		"the gateway stopped otherwise": {lost, gateway{}, lost, false, true},
		"a crashed gateway answered":    {missing, crashed, lost, false, true},
		"it crashed but still serves":   {lost, crashed, ok, false, true},
		"it no longer serves":           {missing, up, lost, false, true},
		"the role was found":            {ok, up, ok, false, true},
		"refused for another reason":    {reply{Status: 403, Code: "AccessDenied"}, up, ok, false, true},
	} {
		symptoms, err := judge(c.reply, c.gateway, c.next)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
