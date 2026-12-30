package group_rollback_removed_image_test

import "testing"

func TestJudge(t *testing.T) {
	old, changed := []string{first, first}, []string{second, second}
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"the removed image is overwritten": {observation{old, changed, old, 0}, true, false},
		"the rollback is refused":          {observation{old, changed, changed, invalid}, false, false},
		"another error":                    {observation{old, changed, changed, 5}, false, true},
		"refused, but overwritten":         {observation{old, changed, old, invalid}, false, true},
		"accepted without an effect":       {observation{old, changed, changed, 0}, false, true},
		"the control is not rolled back":   {observation{changed, changed, old, 0}, false, true},
		"nothing was written after it":     {observation{old, old, old, 0}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
