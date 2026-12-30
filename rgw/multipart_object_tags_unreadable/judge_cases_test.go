package multipart_object_tags_unreadable_test

import "testing"

func TestJudge(t *testing.T) {
	untagged, secret := object{"", allowed}, object{"classification=secret;", denied}
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"the tags are lost":              {observation{untagged, secret, untagged}, true, false},
		"the tags are kept":              {observation{untagged, secret, secret}, false, false},
		"only the policy does not match": {observation{untagged, secret, object{secret.Tags, allowed}}, false, true},
		"only the tags are not returned": {observation{untagged, secret, object{"", denied}}, false, true},
		"the policy denies nothing":      {observation{untagged, object{secret.Tags, allowed}, untagged}, false, true},
		"the policy denies everything":   {observation{object{"", denied}, secret, secret}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
