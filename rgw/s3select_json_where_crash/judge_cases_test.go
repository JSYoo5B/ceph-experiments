package s3select_json_where_crash_test

import "testing"

const report = "*** Caught signal (Aborted) **\n in thread ffff thread_name:radosgw\n\n 1: abort()\n"

func TestCrashReport(t *testing.T) {
	for log, want := range map[string]string{
		"start\n" + report + " NOTE: a copy of the executable is needed\n": report,
		"start\n": "",
	} {
		if got := crashReport(log); got != want {
			t.Errorf("%q: got %q", log, got)
		}
	}
}

func TestJudge(t *testing.T) {
	object, lost := reply{Status: 200, Body: data}, reply{Lost: true}
	up, down := gateway{Running: true}, gateway{Crash: report}
	for name, c := range map[string]struct {
		query                 reply
		gateway               gateway
		get                   reply
		reproduced, wantError bool
	}{
		"it crashed":                  {lost, down, lost, true, false},
		"it crashed after the header": {reply{Status: 200, Lost: true}, down, lost, true, false},
		"an error in the answer":      {reply{Status: 200, Body: "s3select-ProcessingTime-Error"}, up, object, false, false},
		"the query was refused":       {reply{Status: 400}, up, object, false, false},
		"it stopped without a report": {lost, gateway{}, lost, false, true},
		"only the connection ended":   {lost, up, object, false, true},
		"a server error":              {reply{Status: 500}, up, object, false, true},
		"the object changed":          {reply{Status: 200}, up, reply{Status: 200}, false, true},
	} {
		symptoms, err := judge(c.query, c.gateway, c.get)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
