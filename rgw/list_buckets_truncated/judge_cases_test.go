package list_buckets_truncated_test

import "testing"

func TestJudge(t *testing.T) {
	buckets := []string{"a", "b", "c", "d", "e", "f", "g"}
	for name, c := range map[string]struct {
		listed                []string
		reproduced, wantError bool
	}{
		"the first chunk": {buckets[:5], true, false},
		"all buckets":     {buckets, false, false},
		"no bucket":       {nil, false, true},
		"six buckets":     {buckets[:6], false, true},
		"other buckets":   {buckets[2:], false, true},
	} {
		symptoms, err := judge(buckets, c.listed)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
