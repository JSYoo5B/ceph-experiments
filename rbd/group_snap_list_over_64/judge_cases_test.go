package group_snap_list_over_64_test

import (
	"slices"
	"testing"
)

func TestJudge(t *testing.T) {
	var all []string
	for i := range chunk + 1 {
		all = append(all, snapshot(i))
	}
	full := all[:chunk:chunk]
	repeated := append(slices.Repeat(full, 16), all[chunk])
	for name, c := range map[string]struct {
		full, more       []string
		symptom, failure bool
	}{
		"the first ones are repeated":   {full, repeated, true, false},
		"every snapshot is listed":      {full, all, false, false},
		"the last one is missing":       {full, full, false, true},
		"one replaces another":          {full, append(full, all[0]), false, true},
		"the control has a gap":         {full[1:], all, false, true},
		"the control has repetitions":   {repeated, repeated, false, true},
		"the list has an unknown entry": {full, append(full, "other"), false, true},
	} {
		symptoms, err := judge(c.full, c.more)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
