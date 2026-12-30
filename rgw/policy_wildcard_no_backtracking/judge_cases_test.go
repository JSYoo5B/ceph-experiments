package policy_wildcard_no_backtracking_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		upload                upload
		reproduced, wantError bool
	}{
		"stored":                 {upload{200, "", true}, true, false},
		"refused":                {upload{403, "AccessDenied", false}, false, false},
		"answered, not stored":   {upload{200, "", false}, false, true},
		"refused, but stored":    {upload{403, "AccessDenied", true}, false, true},
		"refused for the signer": {upload{403, "SignatureDoesNotMatch", false}, false, true},
		"a server error":         {upload{500, "InternalError", false}, false, true},
	} {
		symptoms, err := judge(c.upload)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
