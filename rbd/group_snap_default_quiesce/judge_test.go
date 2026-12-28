package group_snap_default_quiesce_test

import (
	"fmt"
	"slices"
)

func judgeQuiesce(events map[string][]string) ([]string, error) {
	pair := []string{"quiesce", "unquiesce"}
	for _, key := range []string{"image-required", "group-required", "image-skip", "group-skip"} {
		seq := events[key]
		if seq == nil || (len(seq) != 0 && !slices.Equal(seq, pair)) {
			return nil, fmt.Errorf("missing or invalid callbacks for %s: %#v", key, seq)
		}
	}
	if len(events["image-required"]) == 0 || len(events["group-required"]) == 0 || len(events["image-skip"]) != 0 {
		return nil, fmt.Errorf("quiesce controls failed: %v", events)
	}
	if len(events["group-skip"]) != 0 {
		return []string{"group-skip notified watcher"}, nil
	}
	return nil, nil
}
