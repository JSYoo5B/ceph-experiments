package bi_list_ignores_max_entries_test

import "testing"

func TestJudge(t *testing.T) {
	for entries, c := range map[int]struct{ symptom, failure bool }{
		objects: {true, false},
		limit:   {false, false},
		0:       {false, true},
		50:      {false, true},
	} {
		symptoms, err := judge(entries)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%d entries: got %q, %v", entries, symptoms, err)
		}
	}
}
