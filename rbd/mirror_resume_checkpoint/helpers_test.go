package mirror_resume_checkpoint

import (
	"bytes"
	"slices"
	"testing"
)

func TestCompareObjects(t *testing.T) {
	fill := func(values ...byte) []byte {
		var data []byte
		for _, v := range values {
			data = append(data, bytes.Repeat([]byte{v}, objectSize)...)
		}
		return data
	}
	old, latest := fill(1, 1, 1), fill(2, 2, 2)
	mixed := fill(2, 1, 2)
	mixed[3*objectSize-1] = 1
	if got, err := compareObjects(mixed, old, latest); err != nil || !slices.Equal(got, objects{"new", "old", "other"}) {
		t.Errorf("got %v, %v", got, err)
	}
	if got, err := compareObjects(mixed[:objectSize], old, latest); err == nil {
		t.Errorf("accepted a short read: %v", got)
	}
}

// parse returns the objects for a string with n for new, o for old and x for other.
func parse(states string) objects {
	var o objects
	for _, s := range states {
		o = append(o, map[rune]string{'n': "new", 'o': "old", 'x': "other"}[s])
	}
	return o
}

func TestCheckKill(t *testing.T) {
	for name, c := range map[string]struct {
		checkpoint uint64
		atKill     string
		ok         bool
	}{
		"later objects are copied":           {2, "nnonon", true},
		"nothing later is copied":            {3, "nnnooo", true},
		"no checkpoint":                      {0, "oonooo", false},
		"behind the last object":             {6, "nnnnnn", false},
		"the object is already copied":       {2, "nnnooo", false},
		"the object has other data":          {2, "nnxooo", false},
		"an object below it was not copied":  {3, "nonooo", false},
		"an object below it has other data":  {3, "nxnooo", false},
		"the image has no objects to choose": {1, "", false},
	} {
		if err := checkKill(c.checkpoint, parse(c.atKill)); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestResumedObjects(t *testing.T) {
	for states, c := range map[string]struct{ onlyOld, allNew bool }{
		"nnonnn": {onlyOld: true},
		"nnnnnn": {allNew: true},
		"nnonon": {},
		"nnonxn": {},
		"nnxnnn": {},
		"nnnnon": {},
		"nn":     {allNew: true},
		"":       {},
	} {
		if o := parse(states); o.onlyOld(2) != c.onlyOld || o.allNew() != c.allNew {
			t.Errorf("%q: only the object 2 is old: %t, all are new: %t", states, o.onlyOld(2), o.allNew())
		}
	}
}
