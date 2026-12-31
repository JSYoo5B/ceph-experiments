package long_key_location_leaks_memory

import (
	"strings"
	"testing"
)

func TestCompareLocation(t *testing.T) {
	want := strings.Repeat("a", 1050)
	for name, c := range map[string]struct {
		body string
		want location
	}{
		"right":      {"<R><Location>" + want + "</Location></R>", location{1050, 1050, 1050, true}},
		"other data": {"<R><Location>" + want[:1023] + "\x00\xff" + "</Location></R>", location{1050, 1025, 1023, false}},
		"cut off":    {"<R><Location>" + want[:1023] + "</Location></R>", location{1050, 1023, 1023, true}},
		"missing":    {"<R></R>", location{1050, 0, 0, true}},
	} {
		got := compareLocation(c.body, want)
		if got != c.want || got.right() != (name == "right") {
			t.Errorf("%s: got %+v, right %t, want %+v", name, got, got.right(), c.want)
		}
	}
}
