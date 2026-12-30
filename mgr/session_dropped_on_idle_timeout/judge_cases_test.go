package session_dropped_on_idle_timeout_test

import "testing"

func TestJudge(t *testing.T) {
	open := activity{Reports: 60}
	for name, c := range map[string]struct {
		short, control        activity
		reproduced, wantError bool
	}{
		"both stay open":         {open, open, false, false},
		"closed as idle":         {activity{58, 3, 3}, open, true, false},
		"closed once":            {activity{59, 1, 1}, open, false, true},
		"closed for another":     {activity{58, 0, 3}, open, false, true},
		"not opened again":       {activity{58, 3, 2}, open, false, true},
		"no reports":             {activity{0, 3, 3}, open, false, true},
		"the control was closed": {activity{58, 3, 3}, activity{58, 1, 1}, false, true},
		"the control is silent":  {open, activity{}, false, true},
	} {
		symptoms, err := judge(c.short, c.control)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}

func TestReadActivity(t *testing.T) {
	const log = `2026-01-01T00:00:00.000+0000 7f 20 mgrc operator() encoded 1234 bytes
2026-01-01T00:00:01.000+0000 7f  1 --2- 10.0.0.5:0/1 >> [v2:10.0.0.2:6800/7,v1:10.0.0.2:6801/7] conn(0x1 0x2 :-1 s=READY).tick idle (61000000) for more than 60000000 us, fault.
2026-01-01T00:00:01.000+0000 7f  1 -- 10.0.0.5:0/1 >> [v2:10.0.0.3:6800/9,v1:10.0.0.3:6801/9] conn(0x1 0x2 :-1 s=READY).tick idle (61000000) for more than 60000000 us, fault.
2026-01-01T00:00:02.000+0000 7f  4 mgrc reconnect Starting new session with [v2:10.0.0.2:6800/7,v1:10.0.0.2:6801/7]
`
	if got := readActivity(log, "v2:10.0.0.2:6800/7"); got != (activity{1, 1, 1}) {
		t.Errorf("got %+v", got)
	}
}
