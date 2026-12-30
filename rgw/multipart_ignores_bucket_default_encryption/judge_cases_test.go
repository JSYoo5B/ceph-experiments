package multipart_ignores_bucket_default_encryption_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		state                 state
		reproduced, wantError bool
	}{
		"it is plain text":        {plain, true, false},
		"it is encrypted":         {encrypted, false, false},
		"only the report says so": {state{Algorithm: "aws:kms", Key: "tc-key", PlainText: true}, false, true},
		"it has another key":      {state{Algorithm: "aws:kms", Key: "other"}, false, true},
		"neither report nor text": {state{}, false, true},
	} {
		symptoms, err := judge(c.state)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
