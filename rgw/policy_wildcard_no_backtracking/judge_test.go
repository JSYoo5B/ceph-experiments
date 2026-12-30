package policy_wildcard_no_backtracking_test

import (
	"fmt"
	"net/http"
)

// upload is the answer to a PUT and whether the object exists after it.
type upload struct {
	Status int
	Code   string
	Exists bool
}

func (u upload) stored() bool { return u.Status == http.StatusOK && u.Exists }

func (u upload) refused() bool {
	return u.Status == http.StatusForbidden && u.Code == "AccessDenied" && !u.Exists
}

// judge returns the symptom that the denied upload was stored. Without it the
// upload must have been refused.
func judge(u upload) ([]string, error) {
	switch {
	case u.stored():
		return []string{"an object was stored under a key that the policy denies"}, nil
	case !u.refused():
		return nil, fmt.Errorf("the upload was neither stored nor refused: %+v", u)
	}
	return nil, nil
}
