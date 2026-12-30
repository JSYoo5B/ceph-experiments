package lc_dm_expiration_page_boundary_test

import (
	"slices"
	"testing"
)

func TestJudge(t *testing.T) {
	before := append(slices.Repeat([]entry{{"filler", false}}, page-3),
		entry{"middle", true}, entry{"middle", false}, entry{"target", true}, entry{"target", false}, entry{"z-alone", true})
	without := func(keys ...string) []entry {
		return slices.DeleteFunc(slices.Clone(before), func(e entry) bool { return e.Marker && slices.Contains(keys, e.Key) })
	}
	deleted, back := answer{404, "NoSuchKey", ""}, answer{200, "", data}
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"the object is back":                  {observation{1, before, without("z-alone", "target"), deleted, back}, true, false},
		"the marker is kept":                  {observation{1, before, without("z-alone"), deleted, deleted}, false, false},
		"the lone marker is kept":             {observation{1, before, before, deleted, deleted}, false, true},
		"the other object is back":            {observation{1, before, without("z-alone", "middle"), back, deleted}, false, true},
		"the index has more shards":           {observation{11, before, without("z-alone", "target"), deleted, back}, false, true},
		"the marker is not at the end":        {observation{1, before[1:], without("z-alone", "target"), deleted, back}, false, true},
		"kept, but the object is back":        {observation{1, before, without("z-alone"), deleted, back}, false, true},
		"removed, but the object is not back": {observation{1, before, without("z-alone", "target"), deleted, deleted}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
