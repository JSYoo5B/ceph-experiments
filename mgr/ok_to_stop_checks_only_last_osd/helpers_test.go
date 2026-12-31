package ok_to_stop_checks_only_last_osd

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
