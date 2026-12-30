package admin_object_put_versioned_overwrite_test

import "testing"

func TestJudge(t *testing.T) {
	first, second, third := version{Data: "first data"}, version{Data: "second data"}, version{Data: "third data"}
	null := func(v version) version { return version{v.Data, true} }
	all, stored := []version{third, second, first}, []version{second, first}
	replaced, lost := []version{null(second), first}, []version{null(third), first}
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"the second upload is replaced":   {observation{all, replaced, lost}, true, false},
		"every upload has a version":      {observation{all, stored, all}, false, false},
		"the second upload is not stored": {observation{all, all[2:], lost}, false, true},
		"the third upload is not stored":  {observation{all, replaced, replaced}, false, true},
		"a version with an ID is lost":    {observation{all, stored, []version{third, first}}, false, true},
		"the ID null comes later":         {observation{all, stored, lost}, false, true},
		"the first upload is lost":        {observation{all, stored, []version{third, second}}, false, true},
		"only the last upload is left":    {observation{all, replaced, []version{null(third)}}, false, true},
		"the control lost a version":      {observation{lost, replaced, lost}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
