package s3select_json_where_crash_test

import (
	"strings"
	"testing"
)

const report = "*** Caught signal (Aborted) **\n in thread ffff thread_name:radosgw\n\n 1: abort()\n 2: (" + fromClause + "s3selectEngine::s3select*)+0x78f) [0x55febe506d1f]\n"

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
		"a segmentation fault":        {lost, gateway{Crash: strings.Replace(report, "Aborted", "Segmentation fault", 1)}, lost, true, false},
		"it crashed elsewhere":        {lost, gateway{Crash: strings.Replace(report, fromClause, "s3selectEngine::s3select::parse_query(", 1)}, lost, false, true},
		"another signal":              {lost, gateway{Crash: strings.Replace(report, "Aborted", "Bus error", 1)}, lost, false, true},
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
