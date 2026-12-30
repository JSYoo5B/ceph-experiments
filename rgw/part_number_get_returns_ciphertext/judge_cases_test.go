package part_number_get_returns_ciphertext_test

import "testing"

func TestJudge(t *testing.T) {
	whole, plain, all := answer{200, 12, object}, answer{206, 8, part}, answer{200, 12, object}
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"other bytes":                       {observation{whole, plain, answer{206, 8, other}}, true, false},
		"the part":                          {observation{whole, plain, plain}, false, false},
		"the parameter is ignored":          {observation{whole, all, all}, false, false},
		"another length":                    {observation{whole, plain, answer{206, 9, other}}, false, true},
		"an error":                          {observation{whole, plain, answer{400, 8, other}}, false, true},
		"the whole object cannot be read":   {observation{answer{200, 12, other}, plain, plain}, false, true},
		"the plain part cannot be read":     {observation{whole, answer{206, 8, other}, plain}, false, true},
		"only the plain part is a real one": {observation{whole, plain, all}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}

func TestContent(t *testing.T) {
	for body, want := range map[string]string{"ab": part, "abc": object, "abd": other, "a": other, "xb": other} {
		if got := content([]byte(body), []byte("ab"), []byte("c")); got != want {
			t.Errorf("%q: got %s, want %s", body, got, want)
		}
	}
}
