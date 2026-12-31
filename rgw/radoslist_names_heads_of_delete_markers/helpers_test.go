package radoslist_names_heads_of_delete_markers

import (
	"slices"
	"testing"
)

func TestDiff(t *testing.T) {
	got := diff([]string{"a", "b", "c"}, []string{"b", "d"})
	if !slices.Equal(got.OnlyListed, []string{"a", "c"}) || !slices.Equal(got.OnlyStored, []string{"d"}) {
		t.Errorf("got %+v", got)
	}
}
