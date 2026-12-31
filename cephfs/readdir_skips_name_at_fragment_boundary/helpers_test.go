package readdir_skips_name_at_fragment_boundary

import "testing"

func TestStartsAt(t *testing.T) {
	for name, c := range map[string]struct {
		fragments []fragment
		hash      uint32
		want      bool
	}{
		"the whole directory":             {[]fragment{{0, 0}}, 0x800000, false},
		"another start":                   {[]fragment{{0, 1}, {0xc00000, 2}}, 0x800000, false},
		"the start":                       {[]fragment{{0, 1}, {0x800000, 1}}, 0x800000, true},
		"the whole directory starts at 0": {[]fragment{{0, 0}}, 0, false},
	} {
		if got := startsAt(c.fragments, c.hash); got != c.want {
			t.Errorf("%s: %t", name, got)
		}
	}
}

func TestSameNames(t *testing.T) {
	names := []string{"a", "b", "c"}
	for name, c := range map[string]struct {
		got  []string
		want bool
	}{
		"another order":  {[]string{"c", "a", "b"}, true},
		"one is missing": {[]string{"c", "b"}, false},
		"one is twice":   {[]string{"c", "a", "b", "b"}, false},
		"another name":   {[]string{"a", "b", "d"}, false},
		"nothing":        {nil, false},
	} {
		if got := sameNames(c.got, names); got != c.want {
			t.Errorf("%s: %t", name, got)
		}
	}
}
