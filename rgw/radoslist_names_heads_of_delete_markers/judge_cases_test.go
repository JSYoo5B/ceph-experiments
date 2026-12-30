package radoslist_names_heads_of_delete_markers_test

import (
	"slices"
	"testing"
)

func TestJudge(t *testing.T) {
	const marker, version = "id__:marker_key", "id__:version_key"
	for name, c := range map[string]struct {
		difference
		symptom, failure bool
	}{
		"equal":                    {difference{}, false, false},
		"the head of the marker":   {difference{[]string{marker}, nil}, true, false},
		"the version is lost":      {difference{[]string{version}, nil}, false, true},
		"both are only listed":     {difference{[]string{marker, version}, nil}, false, true},
		"an object without a name": {difference{nil, []string{version}}, false, true},
		"a wrong name for it":      {difference{[]string{marker}, []string{version}}, false, true},
	} {
		symptoms, err := judge(c.difference, marker)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}

func TestDiff(t *testing.T) {
	got := diff([]string{"a", "b", "c"}, []string{"b", "d"})
	if !slices.Equal(got.OnlyListed, []string{"a", "c"}) || !slices.Equal(got.OnlyStored, []string{"d"}) {
		t.Errorf("got %+v", got)
	}
}
