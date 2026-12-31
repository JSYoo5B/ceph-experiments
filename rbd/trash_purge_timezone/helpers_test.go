package trash_purge_timezone

import (
	"testing"
	"time"
)

func TestCheckEndedBy(t *testing.T) {
	const cutoff = 1_800_000_000
	at := time.Unix(cutoff, 0)
	for name, c := range map[string]struct {
		second int64
		want   int
		ok     bool
	}{
		"two have ended":             {cutoff - 4*3600, 2, true},
		"one has ended":              {cutoff + 3600, 1, true},
		"another number":             {cutoff - 4*3600, 1, false},
		"one ends just before":       {cutoff - 1, 2, false},
		"one ends just after":        {cutoff + 1700, 1, false},
		"one ends after the margin":  {cutoff + 1800, 1, true},
		"one ends before the margin": {cutoff - 1800, 2, true},
	} {
		trash := []trashed{{Name: "first", Deadline: cutoff - 10*3600}, {Name: "second", Deadline: c.second}, {Name: "third", Deadline: cutoff + 5*3600}}
		if err := checkEndedBy(trash, at, c.want); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}
