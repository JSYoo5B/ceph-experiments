package suspended_copy_keeps_olh_test

import (
	"strings"
	"testing"
)

func TestJudge(t *testing.T) {
	good := reply{Status: 200, Body: data}
	up, aborted := gateway{Running: true}, gateway{Crash: "terminate called after throwing an instance of 'ceph::buffer::v15_2_0::end_of_buffer'"}
	for name, c := range map[string]struct {
		control, copied       reply
		gateway               gateway
		reproduced, wantError bool
	}{
		"both can be read":       {good, good, up, false, false},
		"the copy is gone":       {good, reply{Status: 404, Body: "NoSuchKey"}, up, true, false},
		"the copy is empty":      {good, reply{Status: 200}, up, true, false},
		"the gateway crashed":    {good, reply{Lost: true}, aborted, true, false},
		"it was killed":          {good, reply{Lost: true}, gateway{}, false, true},
		"another abort":          {good, reply{Lost: true}, gateway{Crash: "terminate called after throwing an instance of 'std::bad_alloc'"}, false, true},
		"only the answer failed": {good, reply{Lost: true}, up, false, true},
		"a server error":         {good, reply{Status: 500}, up, false, true},
		"it has other bytes":     {good, reply{Status: 200, Body: "older bytes"}, up, false, true},
		"it ended later":         {good, good, aborted, false, true},
		"the control is gone":    {reply{Status: 404}, reply{Status: 404}, up, false, true},
	} {
		symptoms, err := judge(c.control, c.copied, c.gateway)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}

func TestCrashInRequest(t *testing.T) {
	const (
		served  = "====== starting new request req=0x1 =====\n====== req done req=0x1 op status=0 http_status=204 ======\n"
		started = "====== starting new request req=0x2 =====\n"
		thrown  = "terminate called after throwing an instance of 'x'\n"
		signal  = "*** Caught signal (Aborted) **\n in thread"
	)
	for name, c := range map[string]struct {
		log  string
		want bool
	}{
		"in a request":         {served + started + thrown + signal, true},
		"in the first request": {started + thrown + signal, true},
		"after a request":      {served + thrown + signal + started, false},
		"no signal":            {served + started, false},
		"another signal":       {served + started + "*** Caught signal (Segmentation fault) **", false},
	} {
		if got := crashInRequest(c.log); (got != "") != c.want || c.want && !strings.Contains(got, thrown) {
			t.Errorf("%s: %q", name, got)
		}
	}
}
