package encrypted_clone_flatten_test

import "testing"

func TestValidProof(t *testing.T) {
	for _, tc := range []struct {
		output string
		want   bool
	}{
		{"verified flatten cluster 1", true},
		{"partial\nverified flatten cluster 1", false},
		{"", false},
		{"verified restore cluster 1", false},
		{"verified flatten other 1", false},
		{"verified flatten cluster 2", false},
		{"verified flatten cluster 1\npartial", false},
	} {
		if got := validProof(tc.output, "flatten", "cluster", 1); got != tc.want {
			t.Errorf("proof %q: got %t", tc.output, got)
		}
	}
}

func TestPreparedIDs(t *testing.T) {
	const proof = "verified prepare cluster 1"
	if got, err := preparedIDs(proof+"\n10a 10b", "cluster", 1); err != nil || got != (cloneIDs{"10a", "10b"}) {
		t.Fatalf("got %+v, %v", got, err)
	}
	for _, output := range []string{
		"", proof, "10a 10b", proof + "\n10a", proof + "\n10a 10a", proof + "\n10a 10b 10c", proof + "\n10a 10b\nmore",
		"verified flatten cluster 1\n10a 10b", "verified prepare other 1\n10a 10b", "verified prepare cluster 2\n10a 10b",
	} {
		if got, err := preparedIDs(output, "cluster", 1); err == nil {
			t.Errorf("accepted %q as %+v", output, got)
		}
	}
}
