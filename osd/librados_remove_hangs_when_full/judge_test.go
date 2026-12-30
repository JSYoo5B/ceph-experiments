package librados_remove_hangs_when_full_test

import (
	"encoding/json"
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

// isFull reports whether document, the detailed list of pools, has the flag for
// an exceeded quota on the pool.
func isFull(document string) (bool, error) {
	var pools []struct {
		Name  string `json:"pool_name"`
		Flags string `json:"flags_names"`
	}
	if err := json.Unmarshal([]byte(document), &pools); err != nil {
		return false, fmt.Errorf("%w: %s", err, document)
	}
	for _, p := range pools {
		if p.Name == "small" {
			return fullQuota(p.Flags), nil
		}
	}
	return false, fmt.Errorf("no pool small: %s", document)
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
