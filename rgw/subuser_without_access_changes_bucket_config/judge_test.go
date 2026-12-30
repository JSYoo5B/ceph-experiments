package subuser_without_access_changes_bucket_config_test

import (
	"fmt"
	"net/http"
)

// reply is the status of an answer and the S3 code of an error.
type reply struct {
	Status int
	Code   string
}

var denied = reply{Status: http.StatusForbidden, Code: "AccessDenied"}

// settings are what the subusers try to change.
type settings struct {
	Versioning string
	// Origin is the origin that the CORS rule allows.
	Origin string
	// LockDays is the default retention of the bucket with object lock.
	LockDays int
}

// attempt has the answers to the three changes of a subuser, and the settings
// before and after them.
type attempt struct {
	Subuser               string
	Replies               []reply
	Before, Wanted, After settings
}

// judge returns a symptom for each subuser that changed all settings. Without
// one every change must be denied and have no effect.
func judge(attempts []attempt) ([]string, error) {
	var symptoms []string
	for _, a := range attempts {
		accepted, refused := 0, 0
		for _, r := range a.Replies {
			switch r {
			case reply{Status: http.StatusOK}:
				accepted++
			case denied:
				refused++
			}
		}
		switch {
		case accepted == 3 && len(a.Replies) == 3 && a.After == a.Wanted:
			symptoms = append(symptoms, a.Subuser+" changed the versioning, the CORS rules and the object lock rule")
		case refused != 3 || len(a.Replies) != 3 || a.After != a.Before:
			return nil, fmt.Errorf("the changes were neither all made nor all denied: %+v", a)
		}
	}
	if len(attempts) != 2 || len(symptoms) == 1 {
		return nil, fmt.Errorf("the subusers have different results: %+v", attempts)
	}
	return symptoms, nil
}
