package upload_part_copy_skips_source_bucket_policy_test

import (
	"fmt"
	"net/http"
)

// result is the answer to a part copy. Same reports whether the object made from
// the part has the bytes of the source.
type result struct {
	Status int
	Code   string
	Same   bool
}

var (
	copied = result{Status: http.StatusOK, Same: true}
	denied = result{Status: http.StatusForbidden, Code: "AccessDenied"}
)

// judge returns the symptom that the user got the bytes that the policy of the
// source denies. Without it the copy must be denied.
func judge(r result) ([]string, error) {
	switch r {
	case copied:
		return []string{"the user read a denied object through UploadPartCopy"}, nil
	case denied:
		return nil, nil
	}
	return nil, fmt.Errorf("the part was neither copied nor denied: %+v", r)
}
