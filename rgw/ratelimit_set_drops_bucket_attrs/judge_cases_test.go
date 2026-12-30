package ratelimit_set_drops_bucket_attrs_test

import "testing"

func TestJudge(t *testing.T) {
	gone := state{reply{404, "NoSuchBucketPolicy"}, reply{404, "NoSuchTagSet"}, reply{404, "NoSuchLifecycleConfiguration"}, reply{Status: 204}}
	onlyPolicy := untouched
	onlyPolicy.Policy, onlyPolicy.Delete = gone.Policy, gone.Delete
	contradiction := gone
	contradiction.Delete = untouched.Delete
	noBucket := reply{404, "NoSuchBucket"}
	for name, c := range map[string]struct {
		state                 state
		reproduced, wantError bool
	}{
		"all are there":             {untouched, false, false},
		"all are gone":              {gone, true, false},
		"only the policy is gone":   {onlyPolicy, false, true},
		"gone, but denied":          {contradiction, false, true},
		"the bucket is gone":        {state{noBucket, noBucket, noBucket, noBucket}, false, true},
		"denied for another reason": {state{found, found, found, reply{403, "SignatureDoesNotMatch"}}, false, true},
	} {
		symptoms, err := judge(c.state)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
