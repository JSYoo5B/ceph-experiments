package rollback_missing_in_fast_diff

import (
	"slices"
	"testing"
)

func TestParseDiff(t *testing.T) {
	got, err := parseDiff(`[{"offset":0,"length":4,"exists":"true"},{"offset":8,"length":4,"exists":"false"}]`)
	if want := []extent{{0, 4, true}, {8, 4, false}}; err != nil || !slices.Equal(got, want) {
		t.Errorf("got %+v, %v, want %+v", got, err, want)
	}
	if got, err := parseDiff("[]"); err != nil || len(got) != 0 {
		t.Errorf("got %+v, %v for no change", got, err)
	}
}

func TestSize(t *testing.T) {
	if got := size([]extent{{0, 4, true}, {4, 8, true}, {16, 4, false}}); got != 12 {
		t.Errorf("got %d, want 12", got)
	}
}
