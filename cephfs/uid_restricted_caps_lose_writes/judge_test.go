package uid_restricted_caps_lose_writes_test

import "fmt"

const size = 1 << 20

// file has the size of a file, and whether it had the right data.
type file struct {
	Size  int
	Right bool
}

// observation has the files that were written with the key for any user and with the one
// for a single user ID.
type observation struct {
	Any, Single file
}

// judge returns the symptom that the second file is empty.
func judge(o observation) ([]string, error) {
	complete := file{size, true}
	switch {
	case o.Any != complete:
		return nil, fmt.Errorf("control not established: the file of the key for any user: %+v", o.Any)
	case o.Single == file{}:
		return []string{"writes of a client with MDS capabilities for one user ID are lost"}, nil
	case o.Single != complete:
		return nil, fmt.Errorf("the file of the key for one user ID: %+v", o.Single)
	}
	return nil, nil
}
