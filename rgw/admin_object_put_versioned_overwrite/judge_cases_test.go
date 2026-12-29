package admin_object_put_versioned_overwrite_test

import "testing"

func TestJudge(t *testing.T) {
	all := []string{"third data", "second data", "first data"}
	lost := []string{"third data", "first data"}
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"the second upload is replaced": {observation{all, lost}, true, false},
		"every upload has a version":    {observation{all, all}, false, false},
		"the first upload is lost":      {observation{all, []string{"third data", "second data"}}, false, true},
		"only the last upload is left":  {observation{all, []string{"third data"}}, false, true},
		"nothing is stored":             {observation{all, []string{"first data"}}, false, true},
		"the control lost a version":    {observation{lost, lost}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
