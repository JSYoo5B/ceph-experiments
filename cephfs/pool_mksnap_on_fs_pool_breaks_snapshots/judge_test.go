package pool_mksnap_on_fs_pool_breaks_snapshots_test

import "fmt"

// size is the length of the file, and notSupported the exit code of ceph for
// EOPNOTSUPP.
const size, notSupported = 4 << 20, 95

// contents has the numbers of bytes of the first and the second data that a snapshot
// has, and its length.
type contents struct {
	First, Second, Size int
}

// observation has the snapshots from before and after the command, and its exit code.
type observation struct {
	Before, After contents
	ExitCode      int
}

// judge returns the symptom that the snapshot has the data that was written after it.
func judge(o observation) ([]string, error) {
	first, second := contents{First: size, Size: size}, contents{Second: size, Size: size}
	switch {
	case o.Before != first:
		return nil, fmt.Errorf("control not established: the snapshot before the command has %+v", o.Before)
	case o.ExitCode == 0 && o.After == second:
		return []string{"a CephFS snapshot returns newer data after a snapshot of the data pool"}, nil
	case o.ExitCode != notSupported || o.After != first:
		return nil, fmt.Errorf("mksnap ended with %d, and the snapshot after it has %+v", o.ExitCode, o.After)
	}
	return nil, nil
}
