package radoslist_names_heads_of_delete_markers_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		difference
		symptom, failure bool
	}{
		"equal":                    {difference{}, false, false},
		"a name without an object": {difference{1, 0}, true, false},
		"an object without a name": {difference{0, 1}, false, true},
		"both":                     {difference{1, 1}, false, true},
	} {
		symptoms, err := judge(c.difference)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}

func TestDiff(t *testing.T) {
	if got, want := diff([]string{"a", "b", "c"}, []string{"b", "d"}), (difference{2, 1}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
