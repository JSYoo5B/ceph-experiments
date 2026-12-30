package ok_to_stop_checks_only_last_osd_test

import "testing"

func TestParseAnswer(t *testing.T) {
	if a := parseAnswer(0, `{"ok_to_stop":true}`); !a.Safe || a.Refused {
		t.Errorf("got %+v", a)
	}
	if a := parseAnswer(16, "Error EBUSY: unsafe to stop osd(s) at this time (1 PGs are or would become offline)"); a.Safe || !a.Refused {
		t.Errorf("got %+v", a)
	}
	if a := parseAnswer(11, "Error EAGAIN: x"); a.Safe || a.Refused {
		t.Errorf("got %+v", a)
	}
}

func TestJudge(t *testing.T) {
	safe, refused, other := answer{Safe: true}, answer{Refused: true}, answer{}
	const down, up = "undersized+degraded+peered", "active+undersized+degraded"
	for name, c := range map[string]struct {
		o                     observation
		reproduced, wantError bool
	}{
		"called safe":          {observation{safe, refused, down}, true, false},
		"both refused":         {observation{refused, refused, down}, false, false},
		"both called safe":     {observation{safe, safe, down}, false, true},
		"another answer":       {observation{other, refused, down}, false, true},
		"it is really safe":    {observation{safe, refused, up}, false, true},
		"refused without need": {observation{refused, refused, up}, false, true},
		"no state":             {observation{safe, refused, ""}, false, true},
	} {
		symptoms, err := judge(c.o)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
