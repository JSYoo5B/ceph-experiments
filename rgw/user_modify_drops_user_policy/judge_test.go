package user_modify_drops_user_policy_test

import (
	"fmt"
	"net/http"
	"slices"
)

type answer struct {
	Status int
	Code   string
}

// outcome is the list of the policies of the user and the answer to a
// CreateBucket of the user.
type outcome struct {
	List     answer
	Policies []string
	Create   answer
}

// enforced reports whether the policy is listed and denies the bucket.
func (o outcome) enforced() bool {
	return o.List.Status == http.StatusOK && slices.Equal(o.Policies, []string{policyName}) &&
		o.Create == answer{http.StatusForbidden, "AccessDenied"}
}

// judge returns the symptoms that the user has no policy and created a bucket.
// A user without policies gets an empty list or NoSuchEntity. Without the
// symptoms the policy must be in force.
func judge(o outcome) ([]string, error) {
	none := len(o.Policies) == 0 && (o.List.Status == http.StatusOK || o.List == answer{http.StatusNotFound, "NoSuchEntity"})
	switch {
	case none && o.Create.Status == http.StatusOK:
		return []string{
			"the inline policy of the user is gone",
			"the user created a bucket that the policy denied",
		}, nil
	case !o.enforced():
		return nil, fmt.Errorf("the policy is neither in force nor gone: %+v", o)
	}
	return nil, nil
}
