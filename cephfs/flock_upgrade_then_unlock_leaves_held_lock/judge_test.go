package flock_upgrade_then_unlock_leaves_held_lock_test

// observation has whether the other client gets an exclusive lock without an upgrade, whether
// the upgrade waited and was interrupted, and whether the other client gets the lock then.
type observation struct {
	Control, Waited, Interrupted, Exclusive bool
}

// judge returns the symptom that a lock without an owner is left.
func judge(o observation) ([]string, error) {
	if !o.Exclusive {
		return []string{"no client gets an exclusive lock, although all have unlocked the file"}, nil
	}
	return nil, nil
}
