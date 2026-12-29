package encrypted_migration_source_returns_ciphertext_test

import "testing"

func TestJudge(t *testing.T) {
	data, encrypted := read{Content: plaintext}, read{raw, 4096}
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"encrypted bytes":             {observation{4096, data, encrypted, data}, true, false},
		"the data":                    {observation{4096, data, data, data}, false, false},
		"something else":              {observation{4096, data, read{Content: other}, data}, false, true},
		"the original image is wrong": {observation{4096, encrypted, encrypted, data}, false, true},
		"wrong data after the end":    {observation{4096, data, encrypted, encrypted}, false, true},
		"the image is not encrypted":  {observation{0, data, data, data}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
