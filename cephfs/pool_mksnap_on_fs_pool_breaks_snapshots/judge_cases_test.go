package pool_mksnap_on_fs_pool_breaks_snapshots_test

import "testing"

func TestJudge(t *testing.T) {
	first, second := contents{First: size, Size: size}, contents{Second: size, Size: size}
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"the snapshot has newer data":    {observation{first, second, 0}, true, false},
		"the command is refused":         {observation{first, first, notSupported}, false, false},
		"another error":                  {observation{first, first, 22}, false, true},
		"accepted without an effect":     {observation{first, first, 0}, false, true},
		"refused, but newer data":        {observation{first, second, notSupported}, false, true},
		"only a part of the data is new": {observation{first, contents{1, size - 1, size}, 0}, false, true},
		"the control has newer data":     {observation{second, second, 0}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
