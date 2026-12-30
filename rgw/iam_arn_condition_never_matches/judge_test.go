package iam_arn_condition_never_matches_test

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

// object is the answer to a HEAD: its status and the KMS key that the object has.
type object struct {
	Status int
	Key    string
}

// judge returns the symptom that the gateway stored the object that the policy
// denies. Without it the HEAD must say that there is no object.
func judge(r reply, o object) ([]string, error) {
	switch {
	case r == reply{Status: http.StatusOK} && o == object{Status: http.StatusOK, Key: keyTwo}:
		return []string{"an upload that ArnNotEquals denies was stored"}, nil
	case r != denied || o != object{Status: http.StatusNotFound}:
		return nil, fmt.Errorf("the upload was neither stored nor denied: %+v, HEAD %+v", r, o)
	}
	return nil, nil
}
