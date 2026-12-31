package blocklist_entry_keeps_first_expiry

import (
	"testing"
	"time"
)

func TestFind(t *testing.T) {
	entries := expiries{"192.0.2.1:0/0": "2026-01-02T03:04:05.678901+0000", "cidr:192.0.2.0:0/24": "2026-01-03T03:04:05.678901+0000"}
	for target, day := range map[string]int{"192.0.2.1": 2, "192.0.2.0/24": 3} {
		if got, found := entries.find(target); !found || got.Day() != day {
			t.Errorf("%s: got %s, %t", target, got, found)
		}
	}
	if _, found := entries.find("192.0.2.0"); found {
		t.Error("found an address that is only a range")
	}
}

func TestMoved(t *testing.T) {
	now := time.Now()
	if !moved(now, now.Add(3002*time.Second), 3000*time.Second) || moved(now, now, 3000*time.Second) {
		t.Error("a change of 3000 seconds is not told from none")
	}
}
