package encrypted_fast_diff_offsets_test

import "testing"

func TestJudge(t *testing.T) {
	written := []extent{{0, 4096}, {20 * mib, 4096}}
	right := []extent{{0, 4 * mib}, {20 * mib, 4 * mib}}
	shifted := []extent{{0, 4 * mib}, {4 * mib, 4 * mib}, {24 * mib, 4 * mib}}
	plain := image{64 * mib, written, right}
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"the offsets are shifted":     {observation{plain, image{60 * mib, written, shifted}}, true, false},
		"the offsets are right":       {observation{plain, image{60 * mib, written, right}}, false, false},
		"an object is missing":        {observation{plain, image{60 * mib, written, right[:1]}}, false, true},
		"one object too many":         {observation{plain, image{60 * mib, written, append(right[:2:2], extent{24 * mib, 4 * mib})}}, false, true},
		"the parts are wrong":         {observation{plain, image{60 * mib, shifted, right}}, false, true},
		"the plain image is shifted":  {observation{image{64 * mib, written, shifted}, image{60 * mib, written, shifted}}, false, true},
		"the image has no encryption": {observation{plain, image{64 * mib, written, right}}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
