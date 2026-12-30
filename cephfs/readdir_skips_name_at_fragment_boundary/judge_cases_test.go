package readdir_skips_name_at_fragment_boundary_test

import "testing"

func TestStartsAt(t *testing.T) {
	for name, c := range map[string]struct {
		fragments []fragment
		want      bool
	}{
		"the whole directory": {[]fragment{{0, 0}}, false},
		"another start":       {[]fragment{{0, 1}, {0xc00000, 2}}, false},
		"the start":           {[]fragment{{0, 1}, {0x800000, 1}}, true},
	} {
		if got := startsAt(c.fragments, 0x800000); got != c.want {
			t.Errorf("%s: %t", name, got)
		}
	}
	if startsAt([]fragment{{0, 0}}, 0) {
		t.Error("the whole directory has no boundary")
	}
}

func TestJudge(t *testing.T) {
	others := []string{"b", "c"}
	all, without := []string{"c", "a", "b"}, []string{"c", "b"}
	for name, c := range map[string]struct {
		listing               listing
		reproduced, wantError bool
	}{
		"both lack the name":    {listing{without, without}, true, false},
		"both have all names":   {listing{all, all}, false, false},
		"only one lacks it":     {listing{without, all}, false, true},
		"another name is lost":  {listing{[]string{"a", "b"}, []string{"a", "b"}}, false, true},
		"a name is there twice": {listing{append(all, "b"), all}, false, true},
		"nothing is listed":     {listing{}, false, true},
	} {
		symptoms, err := judge(c.listing, "a", others)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
