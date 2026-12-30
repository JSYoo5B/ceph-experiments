package radoslist_wrong_name_for_underscore_key_test

import (
	"slices"
	"testing"
)

func TestJudge(t *testing.T) {
	const head, wrong, version = "id___key", "id____key", "id__:version__key"
	for name, c := range map[string]struct {
		difference
		symptom, failure bool
	}{
		"equal":                  {difference{}, false, false},
		"a wrong name":           {difference{[]string{wrong}, []string{head}}, true, false},
		"no name":                {difference{nil, []string{head}}, true, false},
		"only a wrong name":      {difference{[]string{wrong}, nil}, false, true},
		"another wrong name":     {difference{[]string{"id__key"}, []string{head}}, false, true},
		"the version is missing": {difference{nil, []string{version}}, false, true},
		"nothing is in the list": {difference{nil, []string{head, version}}, false, true},
	} {
		symptoms, err := judge(c.difference, "id")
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
