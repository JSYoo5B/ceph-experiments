package role_delete_not_replicated_test

import (
	"fmt"
	"net/http"
)

// answer is the status of a request and, unless it is 200, the error code.
type answer struct {
	Status int
	Error  string
}

// result has the answers of a zone to GetRole and AssumeRole for the role.
type result struct {
	Get, Assume answer
}

// judge returns the symptom that the second zone still has the role. before and
// after are its answers before and after the deletion, and master is the one of the
// first zone to GetRole after it.
func judge(before result, master answer, after result) ([]string, error) {
	ok := answer{Status: http.StatusOK}
	switch {
	case before != result{ok, ok}:
		return nil, fmt.Errorf("control not established: the second zone before the deletion: %+v", before)
	case master.Status != http.StatusNotFound:
		return nil, fmt.Errorf("control not established: the first zone after the deletion: %+v", master)
	case after == result{ok, ok}:
		return []string{"the second zone returns the deleted role and gives out credentials for it"}, nil
	case after.Get.Status != http.StatusNotFound || after.Assume.Status < 400 || after.Assume.Status >= 500:
		return nil, fmt.Errorf("the second zone after the deletion: %+v", after)
	}
	return nil, nil
}
