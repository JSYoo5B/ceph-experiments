package subvolume_deauthorize_drops_mon_cap_test

import "testing"

func TestJudge(t *testing.T) {
	key := func(mon, mds string, u use) state {
		s := state{Use: u}
		s.Caps.Mon, s.Caps.MDS = mon, mds
		return s
	}
	const one, both = "allow rw path=/a", "allow rw path=/a, allow rw path=/b"
	works, fails := use{Mounted: true, Data: true}, use{Error: "timed out"}
	before := key("allow r", both, works)
	for name, c := range map[string]struct {
		before, after    state
		symptom, failure bool
	}{
		"the capability is lost":              {before, key("", one, fails), true, false},
		"the capability is kept":              {before, key("allow r", one, works), false, false},
		"lost, but the mount works":           {before, key("", one, works), false, true},
		"kept, but the mount fails":           {before, key("allow r", one, fails), false, true},
		"the file has other data":             {before, key("allow r", one, use{Mounted: true}), false, true},
		"the other subvolume is still there":  {before, key("", both, fails), false, true},
		"the first subvolume is gone as well": {before, key("", "allow rw path=/b", fails), false, true},
		"the key did not work before":         {key("allow r", both, fails), key("", one, fails), false, true},
	} {
		symptoms, err := judge(observation{"/a", "/b", c.before, c.after})
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
