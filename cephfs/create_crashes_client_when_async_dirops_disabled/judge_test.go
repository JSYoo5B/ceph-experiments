package create_crashes_client_when_async_dirops_disabled_test

import (
	"fmt"
	"regexp"
)

// observation has the number of files that were created, the error of the next one, whether
// ceph-fuse is still running, whether it reported an abort, and whether the cause was that
// it could not decode the long form of the reply.
type observation struct {
	Created                     int
	Error                       string
	Running, Aborted, Undecoded bool
}

// undecoded is the report of the exception that no code catches.
var undecoded = regexp.MustCompile(`terminate called after throwing an instance of '[^']*malformed_input'\s+what\(\):[^\n]*openc_response_t::decode`)

// judge returns the symptom that the client aborts.
func judge(o observation) ([]string, error) {
	switch {
	case o.Created < files && o.Error != "" && !o.Running && o.Aborted && o.Undecoded:
		return []string{"ceph-fuse cannot decode the reply to a create and aborts"}, nil
	case o == observation{Created: files, Running: true}:
		return nil, nil
	}
	return nil, fmt.Errorf("creates without asynchronous operations: %+v", o)
}
