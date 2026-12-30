package multisite_suspended_versioning_delete_not_synced_test

import "testing"

func TestJudge(t *testing.T) {
	deleted := []version{{Marker: true, Null: true}}
	kept := []version{{Marker: true}, {Null: true}}
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"the object is kept":              {observation{deleted, kept, nil, true}, true, false},
		"the same marker":                 {observation{deleted, deleted, nil, false}, false, false},
		"the marker, but still readable":  {observation{deleted, deleted, nil, true}, false, true},
		"kept, but not readable":          {observation{deleted, kept, nil, false}, false, true},
		"a marker with another ID only":   {observation{deleted, kept[:1], nil, false}, false, true},
		"nothing is left":                 {observation{deleted, nil, nil, false}, false, true},
		"the first zone has the object":   {observation{kept, kept, nil, true}, false, true},
		"the other bucket has the object": {observation{deleted, kept, kept[1:], true}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
