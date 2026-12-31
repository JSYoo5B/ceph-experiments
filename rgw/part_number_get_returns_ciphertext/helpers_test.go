package part_number_get_returns_ciphertext

import "testing"

func TestContent(t *testing.T) {
	p := parts{first: []byte("ab"), second: []byte("c")}
	for body, want := range map[string]string{"ab": part, "abc": object, "abd": other, "a": other, "xb": other} {
		if got := content([]byte(body), p); got != want {
			t.Errorf("%q: got %s, want %s", body, got, want)
		}
	}
}
