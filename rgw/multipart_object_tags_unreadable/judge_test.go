package multipart_object_tags_unreadable_test

import (
	"fmt"
	"net/http"
)

// answer is the status of a request and, unless it is 200, the error code.
type answer struct {
	Status int
	Error  string
}

var (
	allowed = answer{Status: http.StatusOK}
	denied  = answer{http.StatusForbidden, "AccessDenied"}
)

// object has the tags that the owner reads and the answer to a read of the user.
type object struct {
	Tags string
	Get  answer
}

// observation has the objects without tags and with the tag from an upload in a
// single request and from a multipart upload.
type observation struct {
	Plain, Single, Multipart object
}

// judge returns the symptom that the multipart upload lost its tags, so that the
// policy does not deny its object.
func judge(o observation) ([]string, error) {
	untagged, secret := object{"", allowed}, object{"classification=secret;", denied}
	switch {
	case o.Plain != untagged || o.Single != secret:
		return nil, fmt.Errorf("control not established: without tags %+v, with a tag %+v", o.Plain, o.Single)
	case o.Multipart == untagged:
		return []string{"the tags of a multipart upload cannot be read and the policy does not see them"}, nil
	case o.Multipart != secret:
		return nil, fmt.Errorf("the multipart upload has %+v", o.Multipart)
	}
	return nil, nil
}
