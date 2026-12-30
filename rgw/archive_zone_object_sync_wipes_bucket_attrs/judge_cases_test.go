package archive_zone_object_sync_wipes_bucket_attrs_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		first, archive   state
		symptom, failure bool
	}{
		"lost":                        {kept, lost, true, false},
		"kept":                        {kept, kept, false, false},
		"lost in both zones":          {lost, lost, false, true},
		"only the tags are lost":      {kept, state{200, 404, 403}, false, true},
		"lost but the user is denied": {kept, state{404, 404, 403}, false, true},
		"the gateway has errors":      {kept, state{500, 500, 500}, false, true},
	} {
		symptoms, err := judge(c.first, c.archive)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
