package zero_length_sync_read_aborts_libcephfs_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		code                  int
		output                string
		reproduced, wantError bool
	}{
		"it returns":               {0, "0\n", false, false},
		"it aborts":                {134, "Striper.cc: 186: FAILED ceph_assert(len > 0)\n\n ceph version\n", true, false},
		"it aborts elsewhere":      {134, "Client.cc: 1: FAILED ceph_assert(in)\n", false, true},
		"it aborts with no reason": {134, "", false, true},
		"it raises an error":       {1, "Traceback", false, true},
		"it returns data":          {0, "1\n", false, true},
	} {
		symptoms, err := judge(newResult(c.code, c.output))
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
