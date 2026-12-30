package post_policy_bucket_field_override_test

import (
	"fmt"
	"net/http"
)

// upload is the answer to a form and whether its bucket has the object.
type upload struct {
	Status int
	Code   string
	Exists bool
}

func (u upload) stored() bool {
	return u.Status == http.StatusNoContent && u.Exists
}

func (u upload) refused() bool {
	return u.Status == http.StatusForbidden && u.Code == "AccessDenied" && !u.Exists
}

// judge returns the symptom that the form stored an object in the bucket that
// its policy does not allow. Without it the form must have been refused.
func judge(u upload) ([]string, error) {
	switch {
	case u.stored():
		return []string{"a form that was signed for another bucket stored its object"}, nil
	case !u.refused():
		return nil, fmt.Errorf("the form was neither stored nor refused for its policy: %+v", u)
	}
	return nil, nil
}
