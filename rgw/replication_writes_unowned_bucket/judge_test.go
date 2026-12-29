package replication_writes_unowned_bucket_test

import (
	"fmt"
	"net/http"
	"slices"
)

// answer is the status of a request and, unless it is 200, the error code.
type answer struct {
	Status int
	Error  string
}

// observation has the answer to a direct upload into the bucket of the other user
// and the keys that both destinations have in the second zone.
type observation struct {
	Direct         answer
	Owned, Foreign []string
}

// judge returns the symptom that the replication wrote into the bucket of the
// other user.
func judge(o observation) ([]string, error) {
	replicated := []string{key}
	switch {
	case o.Direct != answer{http.StatusForbidden, "AccessDenied"}:
		return nil, fmt.Errorf("control not established: a direct upload has the answer %+v", o.Direct)
	case !slices.Equal(o.Owned, replicated):
		return nil, fmt.Errorf("control not established: the bucket of the same user has %q", o.Owned)
	case slices.Equal(o.Foreign, replicated):
		return []string{"the replication writes into a private bucket of another user"}, nil
	case o.Foreign == nil || len(o.Foreign) > 0:
		return nil, fmt.Errorf("the bucket of the other user has %q", o.Foreign)
	}
	return nil, nil
}
