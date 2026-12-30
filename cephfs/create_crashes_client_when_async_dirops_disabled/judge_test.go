package create_crashes_client_when_async_dirops_disabled_test

import "fmt"

// observation has the number of files that were created, the error of the next one, whether
// ceph-fuse is still running and whether it reported an abort.
type observation struct {
	Created          int
	Error            string
	Running, Aborted bool
}

// judge returns the symptom that the client aborts.
func judge(o observation) ([]string, error) {
	switch {
	case o.Created < files && o.Error != "" && !o.Running && o.Aborted:
		return []string{"ceph-fuse aborts on a create"}, nil
	case o == observation{Created: files, Running: true}:
		return nil, nil
	}
	return nil, fmt.Errorf("creates without asynchronous operations: %+v", o)
}
