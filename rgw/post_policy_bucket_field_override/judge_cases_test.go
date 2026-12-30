package post_policy_bucket_field_override_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		upload                upload
		reproduced, wantError bool
	}{
		"stored":                     {upload{204, "", true}, true, false},
		"refused":                    {upload{403, "AccessDenied", false}, false, false},
		"answered, but not stored":   {upload{204, "", false}, false, true},
		"refused, but stored":        {upload{403, "AccessDenied", true}, false, true},
		"refused for its signature":  {upload{403, "SignatureDoesNotMatch", false}, false, true},
		"refused for another reason": {upload{400, "InvalidArgument", false}, false, true},
	} {
		symptoms, err := judge(c.upload)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
