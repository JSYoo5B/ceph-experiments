package librados_remove_hangs_when_full

import "testing"

func TestIsFull(t *testing.T) {
	for document, c := range map[string]struct{ full, wantError bool }{
		`[{"pool_name":".mgr","flags_names":"full_quota"},{"pool_name":"small","flags_names":"hashpspool"}]`: {false, false},
		`[{"pool_name":"small","flags_names":"hashpspool,full,full_quota"}]`:                                 {true, false},
		`[{"pool_name":"small","flags_names":"hashpspool,full"}]`:                                            {false, false},
		`[{"pool_name":"small","flags_names":""}]`:                                                           {false, false},
		`[{"pool_name":".mgr","flags_names":"hashpspool"}]`:                                                  {false, true},
		"a warning\n[]": {false, true},
	} {
		full, err := isFull(document)
		if full != c.full || (err != nil) != c.wantError {
			t.Errorf("%q: %t, %v", document, full, err)
		}
	}
}
