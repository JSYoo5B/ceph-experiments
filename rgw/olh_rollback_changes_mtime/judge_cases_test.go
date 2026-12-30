package olh_rollback_changes_mtime_test

import (
	"testing"
	"time"
)

func TestJudge(t *testing.T) {
	first := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	later := first.Add(3 * time.Second)
	for name, c := range map[string]struct {
		after            times
		symptom, failure bool
	}{
		"both are the same":   {times{first, first}, false, false},
		"the object is newer": {times{later, first}, true, false},
		"the index is newer":  {times{first, later}, false, true},
		"both are newer":      {times{later, later}, false, true},
	} {
		symptoms, err := judge(times{first, first}, c.after)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
