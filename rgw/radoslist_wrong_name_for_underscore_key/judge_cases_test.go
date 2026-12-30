package radoslist_wrong_name_for_underscore_key_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		difference
		symptom, failure bool
	}{
		"equal":                  {difference{}, false, false},
		"a wrong name":           {difference{1, 1}, true, false},
		"no name":                {difference{0, 1}, true, false},
		"only a wrong name":      {difference{1, 0}, false, true},
		"nothing is in the list": {difference{0, 2}, false, true},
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
