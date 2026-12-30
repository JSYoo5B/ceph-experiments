package ratelimit_set_drops_bucket_attrs_test

import (
	"fmt"
	"net/http"
)

// reply is the status of an answer and the S3 code of an error.
type reply struct {
	Status int
	Code   string
}

// state has the answers to a GET of each setting and to a DELETE of the object.
type state struct{ Policy, Tagging, Lifecycle, Delete reply }

var (
	found     = reply{Status: http.StatusOK}
	untouched = state{found, found, found, reply{http.StatusForbidden, "AccessDenied"}}
)

// judge returns the symptoms that the bucket has none of its settings and that
// the deletion was not denied. Without them all must be as before.
func judge(s state) ([]string, error) {
	missing := func(r reply) bool { return r.Status == http.StatusNotFound && r.Code != "NoSuchBucket" }
	switch {
	case missing(s.Policy) && missing(s.Tagging) && missing(s.Lifecycle) && s.Delete.Status == http.StatusNoContent:
		return []string{
			"the policy, the tags and the lifecycle of the bucket are gone",
			"the owner deleted an object that the policy protected",
		}, nil
	case s != untouched:
		return nil, fmt.Errorf("the settings are neither all there nor all gone: %+v", s)
	}
	return nil, nil
}
