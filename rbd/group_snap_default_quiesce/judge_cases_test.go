package group_snap_default_quiesce_test

import (
	"slices"
	"testing"
)

func TestJudgeQuiesce(t *testing.T) {
	pair := []string{"quiesce", "unquiesce"}
	for _, tc := range []struct {
		key                 string
		events              []string
		reproduced, invalid bool
	}{
		{"group-skip", pair, true, false},
		{"group-skip", []string{}, false, false},
		{"group-skip", nil, false, true},
		{"image-required", []string{}, false, true},
		{"group-required", []string{}, false, true},
		{"image-skip", pair, false, true},
		{"image-skip", nil, false, true},
		{"group-skip", []string{"quiesce"}, false, true},
		{"group-skip", []string{"unquiesce", "quiesce"}, false, true},
		{"group-skip", slices.Repeat(pair, 2), false, true},
	} {
		events := map[string][]string{"image-required": pair, "group-required": pair, "image-skip": {}, "group-skip": {}}
		events[tc.key] = tc.events
		got, err := judgeQuiesce(events)
		if (err != nil) != tc.invalid || (len(got) > 0) != tc.reproduced {
			t.Errorf("%#v: %v %v", tc, got, err)
		}
	}
}
