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

// judge returns the symptom that the gateway stored the object that the policy
// denies. key is the KMS key that the object has, or empty without an object.
func judge(r reply, key string) ([]string, error) {
	switch {
	case r == reply{Status: http.StatusOK} && key == keyTwo:
		return []string{"an upload that ArnNotEquals denies was stored"}, nil
	case r != denied || key != "":
		return nil, fmt.Errorf("the upload was neither stored nor denied: %+v, key %q", r, key)
	}
	return nil, nil
}
