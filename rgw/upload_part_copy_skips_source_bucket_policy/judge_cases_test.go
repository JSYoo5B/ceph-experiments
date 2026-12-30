package upload_part_copy_skips_source_bucket_policy_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		result                result
		reproduced, wantError bool
	}{
		"it was copied":      {copied, true, false},
		"it was denied":      {denied, false, false},
		"it has other bytes": {result{Status: 200}, false, true},
		"another refusal":    {result{Status: 403, Code: "SignatureDoesNotMatch"}, false, true},
		"the source is gone": {result{Status: 404, Code: "NoSuchKey"}, false, true},
	} {
		symptoms, err := judge(c.result)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
