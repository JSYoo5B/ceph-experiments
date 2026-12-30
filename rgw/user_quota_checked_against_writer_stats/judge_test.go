package user_quota_checked_against_writer_stats_test

import (
	"fmt"
	"net/http"
)

// reply is the answer to an upload, with the S3 error code of a refused one.
type reply struct {
	Status int
	Code   string
}

var (
	stored  = reply{Status: http.StatusOK}
	refused = reply{Status: http.StatusForbidden, Code: "QuotaExceeded"}
)

// judge returns the symptom that all uploads of the other user were stored, so
// that the bucket has more objects than the quota of its owner allows. Without it
// all must be refused for the quota, and the bucket must be as before.
func judge(replies []reply, objects int) ([]string, error) {
	accepted := 0
	for _, r := range replies {
		switch r {
		case stored:
			accepted++
		case refused:
		default:
			return nil, fmt.Errorf("an upload was neither stored nor refused for the quota: %+v", r)
		}
	}
	switch {
	case len(replies) == 0 || objects != quota+accepted:
		return nil, fmt.Errorf("%d objects after %d of %d uploads were stored", objects, accepted, len(replies))
	case accepted == len(replies):
		return []string{fmt.Sprintf("another user stored %d objects above the user quota of the bucket owner", accepted)}, nil
	case accepted > 0:
		return nil, fmt.Errorf("only %d of %d uploads were stored", accepted, len(replies))
	}
	return nil, nil
}
