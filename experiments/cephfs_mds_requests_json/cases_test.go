package cephfs_mds_requests_json_test

import "testing"

func TestJudge(t *testing.T) {
	a, b := identity{10, 1}, identity{20, 2}
	both := []identity{a, b}
	for name, c := range map[string]struct {
		lossless, ordinary []identity
		lost, invalid      bool
	}{
		"array":          {both, both, false, false},
		"first lost":     {both, []identity{b}, true, false},
		"second lost":    {both, []identity{a}, true, false},
		"one waiter":     {[]identity{a}, []identity{a}, false, true},
		"same inode":     {[]identity{a, {10, 2}}, []identity{a}, false, true},
		"same tid":       {[]identity{a, {20, 1}}, []identity{a}, false, true},
		"unknown waiter": {both, []identity{{20, 1}}, false, true},
		"empty":          {both, nil, false, true},
		"duplicate":      {both, []identity{a, a}, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			symptoms, err := judge(observation{c.lossless, c.ordinary})
			if (err != nil) != c.invalid || (len(symptoms) > 0) != c.lost {
				t.Fatalf("symptoms %v, error %v", symptoms, err)
			}
		})
	}
}
