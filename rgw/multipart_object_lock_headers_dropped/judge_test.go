package multipart_object_lock_headers_dropped_test

import (
	"fmt"
	"net/http"
)

// outcome is the legal hold that a version shows and what a DELETE of the
// version did.
type outcome struct {
	// Hold is the status of the hold, or empty with HoldCode if there is none.
	Hold, HoldCode string
	Delete         int
	DeleteCode     string
	Exists         bool
}

func (o outcome) held() bool {
	return o.Hold == "ON" && o.Delete == http.StatusForbidden && o.DeleteCode == "AccessDenied" && o.Exists
}

// judge returns the symptoms that the version has no legal hold and was
// deleted. Without them the hold must protect it.
func judge(o outcome) ([]string, error) {
	switch {
	case o.Hold == "" && o.HoldCode == "ObjectLockConfigurationNotFoundError" && o.Delete == http.StatusNoContent && !o.Exists:
		return []string{
			"the completed object has no legal hold",
			"its version was deleted",
		}, nil
	case !o.held():
		return nil, fmt.Errorf("the version is neither protected by its hold nor deleted without one: %+v", o)
	}
	return nil, nil
}
