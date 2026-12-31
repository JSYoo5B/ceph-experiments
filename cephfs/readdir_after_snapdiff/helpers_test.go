package readdir_after_snapdiff

import (
	"strings"
	"testing"
)

// at builds a hash-ordered position as the client does: the marker, the hash and the count.
func at(name string, hash, count uint64) dirEntry {
	return dirEntry{Name: name, Next: positionHashOrder | hash<<28 | count}
}

// inFragment builds a position of a listing that is not hash-ordered: the fragment where a
// hash would be, and no marker.
func inFragment(name string, fragment, count uint64) dirEntry {
	return dirEntry{Name: name, Next: fragment<<28 | count}
}

func TestCheckHashes(t *testing.T) {
	for name, c := range map[string]struct {
		entries []dirEntry
		same    bool
		holds   bool
	}{
		// The positions that Tentacle 20.2.4 reported.
		"the same hash":          {[]dirEntry{at("other", 0x7f4abf, 3), at("changed", 0x7f4abf, 4)}, true, true},
		"different hashes":       {[]dirEntry{at("other", 0x6769c5, 3), at("changed", 0xf51016, 3)}, false, true},
		"another order":          {[]dirEntry{at("changed", 0x6769c5, 3), at("other", 0xf51016, 3)}, false, true},
		"no shared hash":         {[]dirEntry{at("other", 0x7f4abf, 3), at("changed", 0x7f4ac0, 3)}, true, false},
		"a shared hash":          {[]dirEntry{at("other", 0x6769c5, 3), at("changed", 0x6769c5, 4)}, false, false},
		"changed name first":     {[]dirEntry{at("changed", 0x7f4abf, 3), at("other", 0x7f4abf, 4)}, true, false},
		"one name":               {[]dirEntry{at("changed", 0x7f4abf, 3)}, true, false},
		"one fragment":           {[]dirEntry{inFragment("other", 0x7f4abf, 3), inFragment("changed", 0x7f4abf, 4)}, true, false},
		"leftmost fragment":      {[]dirEntry{inFragment("other", 0, 3), inFragment("changed", 0, 4)}, true, false},
		"two fragments":          {[]dirEntry{inFragment("other", 1, 3), inFragment("changed", 2, 3)}, false, false},
		"one without the marker": {[]dirEntry{at("other", 0x7f4abf, 3), inFragment("changed", 0x7f4abf, 4)}, true, false},
	} {
		if err := checkHashes(c.entries, c.same, "changed"); (err == nil) != c.holds {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestPosition(t *testing.T) {
	// A hash-ordered position: the marker, the hash, the count.
	hashed := dirEntry{Name: "x", Next: 0xFF<<52 | 0x7f4abf<<28 | 3}
	if !hashed.hashOrdered() || hashed.hash() != 0x7f4abf || positions([]dirEntry{hashed}) != "[x->7f4abf+3 (raw 0xff7f4abf0000003)]" {
		t.Fatalf("hash-ordered: %t %x %s", hashed.hashOrdered(), hashed.hash(), positions([]dirEntry{hashed}))
	}
	// The same bits without the marker are a fragment, and a marker that is not complete is
	// none.
	for _, next := range []uint64{0x7f4abf<<28 | 3, 0x7F<<52 | 0x7f4abf<<28 | 3, 0xFE<<52 | 3, 3} {
		if e := (dirEntry{Name: "x", Next: next}); e.hashOrdered() || !strings.Contains(positions([]dirEntry{e}), "->frag ") {
			t.Fatalf("position %#x counts as hash-ordered: %s", next, positions([]dirEntry{e}))
		}
	}
}

func TestSameNames(t *testing.T) {
	names := []string{"a", "b"}
	for name, c := range map[string]struct {
		got  []string
		want bool
	}{
		"another order":  {[]string{"b", "a"}, true},
		"one is missing": {[]string{"a"}, false},
		"one is twice":   {[]string{"a", "a"}, false},
		"one again":      {[]string{"a", "b", "b"}, false},
		"another name":   {[]string{"a", "b", "c"}, false},
		"nothing":        {nil, false},
	} {
		if got := sameNames(c.got, names); got != c.want {
			t.Errorf("%s: %t", name, got)
		}
	}
}
