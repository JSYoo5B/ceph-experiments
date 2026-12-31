package pybind_writeop_zero_swapped

import (
	"slices"
	"testing"
)

func TestFindZeros(t *testing.T) {
	for name, c := range map[string]struct {
		data []byte
		want []zeros
	}{
		"no zeros":     {[]byte{filler, filler}, nil},
		"one range":    {[]byte{filler, 0, 0, filler}, []zeros{{1, 2}}},
		"at both ends": {[]byte{0, filler, 0, 0}, []zeros{{0, 1}, {2, 2}}},
		"all zeros":    {[]byte{0, 0}, []zeros{{0, 2}}},
	} {
		if got, err := findZeros(c.data); err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: got %+v, %v", name, got, err)
		}
	}
	if got, err := findZeros([]byte{filler, 1}); err == nil {
		t.Errorf("accepted another byte: %+v", got)
	}
}
