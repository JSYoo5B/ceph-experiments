package blocklist_entry_keeps_first_expiry

import (
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestAddAgain adds entries of the blocklist again with another duration.
func TestAddAgain(t *testing.T) {
	// Given entries for addresses and for ranges.
	lab := harness.Start(t)
	kept, changed := 0, 0
	for _, c := range []struct {
		target        string
		first, second time.Duration
	}{
		{"192.0.2.1", 10 * time.Minute, time.Hour},
		{"192.0.2.2", time.Hour, 10 * time.Minute},
		{"198.51.100.0/24", 10 * time.Minute, time.Hour},
		{"203.0.113.0/24", time.Hour, 10 * time.Minute},
	} {
		first := add(lab, c.target, c.first)

		// When each is added again for a longer or a shorter time.
		second := add(lab, c.target, c.second)
		switch {
		case moved(first, second, c.second-c.first):
			changed++
		case second.Equal(first):
			kept++
		default:
			t.Fatalf("%s: the expiry time changed from %s to %s", c.target, first, second)
		}

		// As the control, the new time is right if the entry is removed before.
		remove(lab, c.target)
		if again := add(lab, c.target, c.second); !moved(first, again, c.second-c.first) {
			t.Fatalf("control not established: %s ends at %s after a removal, and before at %s", c.target, again, first)
		}
	}

	// Then the entries end at the time of the last command. The defect is reproduced if they
	// keep the first one, although the commands succeed.
	switch {
	case changed == 0:
		lab.Reproduced("an entry that is added again keeps its first expiry time")
	case kept == 0:
		lab.NotReproduced()
	default:
		t.Fatalf("%d entries have a new expiry time, but %d keep the first one", changed, kept)
	}
}
