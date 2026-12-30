package replication_writes_unowned_bucket_test

import "testing"

func TestJudge(t *testing.T) {
	denied, there := answer{403, "AccessDenied"}, []string{key}
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"the object arrives":        {observation{denied, there, there}, true, false},
		"the bucket stays empty":    {observation{denied, there, []string{}}, false, false},
		"a direct upload succeeds":  {observation{answer{Status: 200}, there, there}, false, true},
		"no replication works":      {observation{denied, []string{}, []string{}}, false, true},
		"the bucket cannot be read": {observation{denied, there, nil}, false, true},
		"it has the direct upload":  {observation{denied, there, []string{"direct"}}, false, true},
		"the gateway has an error":  {observation{answer{500, "InternalError"}, there, there}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
