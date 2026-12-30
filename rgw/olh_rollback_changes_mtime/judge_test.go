package olh_rollback_changes_mtime_test

import (
	"fmt"
	"time"
)

// times has the modification time of a version from the object and from the index.
type times struct {
	Object, Index time.Time
}

// judge returns the symptom that the failed upload changes the time of the object.
func judge(before, after times) ([]string, error) {
	switch {
	case after == before:
		return nil, nil
	case after.Index.Equal(before.Index) && after.Object.After(before.Object):
		return []string{"a failed upload changes the modification time of the object"}, nil
	}
	return nil, fmt.Errorf("the times before %+v and after the failed upload %+v", before, after)
}
