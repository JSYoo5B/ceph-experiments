package radoslist_wrong_name_for_underscore_key

import (
	"slices"
	"testing"
)

func TestNamesWithPrefix(t *testing.T) {
	got := namesWithPrefix("id___key\tid__key\nother_key\nid__:version_key", "id_")
	if want := []string{"id___key", "id__:version_key"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestMissingIn(t *testing.T) {
	if got := missingIn([]string{"b", "d"}, []string{"a", "b", "c"}); !slices.Equal(got, []string{"a", "c"}) {
		t.Errorf("got %q", got)
	}
}
