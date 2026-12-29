package copy_source_preconditions_ignored_test

import (
	"fmt"
	"net/http"
)

// attempt is a conditional copy and what the destination has after it.
type attempt struct {
	Condition string
	Status    int
	Code      string
	Data      string
}

func (a attempt) replaced() bool {
	return a.Status == http.StatusOK && a.Code == "" && a.Data == sourceData
}

// refused reports whether the copy failed for its condition and left the
// destination. RGW answers a failed If-None-Match with 304 instead of 412.
func (a attempt) refused() bool {
	failed := a.Status == http.StatusPreconditionFailed && a.Code == "PreconditionFailed" ||
		a.Status == http.StatusNotModified && a.Condition == ifNoneMatch
	return failed && a.Data == oldData
}

// judge returns the symptom that both copies replaced their destination although
// their condition did not hold. Without it both must have been refused.
func judge(match, noneMatch attempt) ([]string, error) {
	switch {
	case match.replaced() && noneMatch.replaced():
		return []string{
			"a copy with another ETag in " + match.Condition + " replaced the destination",
			"a copy with the current ETag in " + noneMatch.Condition + " replaced the destination",
		}, nil
	case match.refused() && noneMatch.refused():
		return nil, nil
	}
	return nil, fmt.Errorf("the copies were neither both made nor both refused: %+v, %+v", match, noneMatch)
}
