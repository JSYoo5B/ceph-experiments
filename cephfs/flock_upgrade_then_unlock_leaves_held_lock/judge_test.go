package flock_upgrade_then_unlock_leaves_held_lock_test

import "errors"

// observation has whether the other client gets an exclusive lock without an upgrade, whether
// the upgrade waited and was interrupted, and whether the other client gets the lock then.
type observation struct {
	Control, Waited, Interrupted, Exclusive bool
}

// judge returns the symptom that a lock without an owner is left.
func judge(o observation) ([]string, error) {
	switch {
	case !o.Control:
		return nil, errors.New("control not established: the other client gets no exclusive lock without an upgrade")
	case !o.Waited:
		return nil, errors.New("condition not established: the upgrade did not wait")
	case !o.Interrupted:
		return nil, errors.New("condition not established: the unlock did not interrupt the upgrade")
	case !o.Exclusive:
		return []string{"no client gets an exclusive lock, although all have unlocked the file"}, nil
	}
	return nil, nil
}
