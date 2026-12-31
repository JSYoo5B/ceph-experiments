package session_dropped_on_idle_timeout

import "testing"

func TestParseSession(t *testing.T) {
	const log = `2026-01-01T00:00:00.000+0000 7f 20 mgrc operator() encoded 1234 bytes
2026-01-01T00:00:01.000+0000 7f  1 --2- 10.0.0.5:0/1 >> [v2:10.0.0.2:6800/7,v1:10.0.0.2:6801/7] conn(0x1 0x2 :-1 s=READY).tick idle (61000000) for more than 60000000 us, fault.
2026-01-01T00:00:01.000+0000 7f  1 -- 10.0.0.5:0/1 >> [v2:10.0.0.3:6800/9,v1:10.0.0.3:6801/9] conn(0x1 0x2 :-1 s=READY).tick idle (61000000) for more than 60000000 us, fault.
2026-01-01T00:00:02.000+0000 7f  4 mgrc reconnect Starting new session with [v2:10.0.0.2:6800/7,v1:10.0.0.2:6801/7]
`
	if got := parseSession(log, "v2:10.0.0.2:6800/7"); got != (session{1, 1, 1}) {
		t.Errorf("got %+v", got)
	}
}
