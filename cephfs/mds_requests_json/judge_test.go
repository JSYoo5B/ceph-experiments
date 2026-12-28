package mds_requests_json_test

import "fmt"

// identity is the inode and the transaction ID of a waiting lock request.
type identity [2]uint64

// observation is one reply decoded with and without duplicate object members,
// each sorted by identity.
type observation struct {
	Lossless, Ordinary []identity
}

// judge returns a symptom when ordinary decoding loses one of the two requests.
func judge(r observation) ([]string, error) {
	if len(r.Lossless) != 2 {
		return nil, fmt.Errorf("expected two pending locks: %+v", r)
	}
	a, b := r.Lossless[0], r.Lossless[1]
	if a[0] == 0 || a[0] >= b[0] || a[1] == 0 || b[1] == 0 || a[1] == b[1] {
		return nil, fmt.Errorf("expected distinct inodes and transaction IDs: %+v", r)
	}
	if len(r.Ordinary) == 2 && r.Ordinary[0] == a && r.Ordinary[1] == b {
		return nil, nil
	}
	if len(r.Ordinary) == 1 {
		for _, pair := range [][2]identity{{a, b}, {b, a}} {
			if r.Ordinary[0] == pair[0] {
				return []string{fmt.Sprintf("ordinary decoding lost inode/tid %v", pair[1])}, nil
			}
		}
	}
	return nil, fmt.Errorf("unexpected ordinary decode: %+v", r)
}
