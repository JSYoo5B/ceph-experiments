package archive_zone_object_sync_wipes_bucket_attrs_test

import (
	"fmt"
	"net/http"
)

// state has the status of a GET of the policy and of the tags of the bucket, and
// of a GET of the object by the user that the policy denies.
type state struct {
	Policy, Tags, Object int
}

var (
	kept = state{http.StatusOK, http.StatusOK, http.StatusForbidden}
	lost = state{http.StatusNotFound, http.StatusNotFound, http.StatusOK}
)

// judge returns the symptom that the bucket lost its policy and tags in the
// archive zone. first is the bucket in the other zone, which always keeps them.
func judge(first, archive state) ([]string, error) {
	switch {
	case first != kept:
		return nil, fmt.Errorf("control not established: the bucket in the first zone: %+v", first)
	case archive == lost:
		return []string{"the bucket has no policy and tags in the archive zone, and the denied user can read the object there"}, nil
	case archive != kept:
		return nil, fmt.Errorf("the bucket in the archive zone: %+v", archive)
	}
	return nil, nil
}
