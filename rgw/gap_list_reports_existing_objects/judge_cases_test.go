package gap_list_reports_existing_objects_test

import "testing"

func TestJudge(t *testing.T) {
	lost, wrong := report{Large: true}, report{Underscore: true}
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"the underscore is reported": {observation{wrong, report{Underscore: true, Large: true}}, true, false},
		"only the lost object is":    {observation{report{}, lost}, false, false},
		"the lost object is not":     {observation{wrong, wrong}, false, true},
		"nothing is reported":        {observation{}, false, true},
		"all are reported":           {observation{wrong, report{true, true, true}}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
