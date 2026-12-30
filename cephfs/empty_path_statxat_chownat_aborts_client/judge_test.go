package empty_path_statxat_chownat_aborts_client_test

import (
	"fmt"
	"syscall"
)

// owner is the user that the calls of ceph_chownat set.
const owner = 1234

// call is one call of libcephfs in a process of its own.
type call struct {
	Operation string `json:"operation"`
	// Empty reports whether the path was empty, and not the name of a file.
	Empty bool `json:"empty"`
	// Signal ended the process, or is 0 if the call returned Result.
	Signal syscall.Signal `json:"signal"`
	Result int            `json:"result"`
	// Owner is what ceph_statxat read or what the file or directory has after
	// ceph_chownat.
	Owner int `json:"owner"`
}

// judge returns the symptoms that the calls with an empty path aborted the
// client. Both must do so, or both must return. A success of ceph_chownat must
// have changed the owner. The calls with a name are controls and must succeed.
func judge(calls []call) ([]string, error) {
	want := []call{{Operation: "statxat"}, {Operation: "chownat"}, {Operation: "statxat", Empty: true}, {Operation: "chownat", Empty: true}}
	if len(calls) != len(want) {
		return nil, fmt.Errorf("got %d calls, want %d", len(calls), len(want))
	}
	var symptoms []string
	for i, c := range calls {
		if c.Operation != want[i].Operation || c.Empty != want[i].Empty {
			return nil, fmt.Errorf("call %d is %+v", i, c)
		}
		changed := c.Operation != "chownat" || c.Owner == owner
		switch {
		case !c.Empty && (c.Signal != 0 || c.Result != 0 || !changed):
			return nil, fmt.Errorf("control not established: %+v", c)
		case c.Signal == syscall.SIGABRT:
			symptoms = append(symptoms, "ceph_"+c.Operation+" with an empty path aborted the client")
		case c.Signal != 0 || c.Result > 0 || c.Result == 0 && !changed:
			return nil, fmt.Errorf("the call neither aborted nor returned a valid result: %+v", c)
		}
	}
	if len(symptoms) == 1 {
		return nil, fmt.Errorf("only one of the two calls aborted: %v", symptoms)
	}
	return symptoms, nil
}
