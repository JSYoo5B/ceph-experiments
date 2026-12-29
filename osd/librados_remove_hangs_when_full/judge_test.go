package librados_remove_hangs_when_full_test

import (
	"fmt"
	"slices"
	"strings"
)

// operation is how the last operation of the client ended, "done" or "timeout",
// and whether its object exists.
type operation struct {
	Result string `json:"result"`
	Exists bool   `json:"exists"`
}

func (o operation) removed() bool { return o == operation{"done", false} }

// fullQuota reports whether the flags of a pool, separated by commas, have the
// one for an exceeded quota.
func fullQuota(flags string) bool {
	return slices.Contains(strings.Split(flags, ","), "full_quota")
}

// judge returns the symptom that the removal got no answer and the object is
// still there. Without it the object must be gone.
func judge(o operation) ([]string, error) {
	switch {
	case o == operation{"timeout", true}:
		return []string{"the removal from the full pool got no answer and the object is still there"}, nil
	case !o.removed():
		return nil, fmt.Errorf("the removal neither hung nor removed the object: %+v", o)
	}
	return nil, nil
}
