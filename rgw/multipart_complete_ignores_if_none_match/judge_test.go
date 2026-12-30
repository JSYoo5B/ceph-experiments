package multipart_complete_ignores_if_none_match_test

import (
	"fmt"
	"net/http"
)

// result has the answer to an upload with the header and the data of the key after
// it.
type result struct {
	Status int
	Error  string
	Data   string
}

// observation has the results of an upload in a single request to the existing key
// and of multipart uploads to a new and to the existing key.
type observation struct {
	Put, NewKey, Existing result
}

// judge returns the symptom that the multipart upload replaced the existing object.
func judge(o observation) ([]string, error) {
	stored, refused := result{http.StatusOK, "", newData}, result{http.StatusPreconditionFailed, "PreconditionFailed", oldData}
	switch {
	case o.Put != refused || o.NewKey != stored:
		return nil, fmt.Errorf("control not established: a single request %+v, a new key %+v", o.Put, o.NewKey)
	case o.Existing == stored:
		return []string{"the completion of a multipart upload replaces an object despite If-None-Match"}, nil
	case o.Existing != refused:
		return nil, fmt.Errorf("the completion has the result %+v", o.Existing)
	}
	return nil, nil
}
