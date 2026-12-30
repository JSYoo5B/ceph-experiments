package group_rollback_removed_image_test

import (
	"fmt"
	"slices"
)

// The patterns from before and after the snapshot, and the error number for EINVAL.
const (
	first, second = "first", "second"
	invalid       = 22
)

// observation has the patterns of the images: those of the unchanged group after its
// rollback, and those of the other group before and after its rollback. The second
// image was removed from this group. Errno is the error of this rollback.
type observation struct {
	Same, Before, After []string
	Errno               int
}

// judge returns the symptom that the rollback changed the removed image.
func judge(o observation) ([]string, error) {
	switch {
	case !slices.Equal(o.Same, []string{first, first}):
		return nil, fmt.Errorf("control not established: the unchanged group has %v after its rollback", o.Same)
	case !slices.Equal(o.Before, []string{second, second}):
		return nil, fmt.Errorf("condition not established: the images have %v before the rollback", o.Before)
	case o.Errno == 0 && slices.Equal(o.After, []string{first, first}):
		return []string{"the rollback of a group overwrites an image that was removed from the group"}, nil
	case o.Errno != invalid || !slices.Equal(o.After, o.Before):
		return nil, fmt.Errorf("the rollback ended with %d, and the images have %v", o.Errno, o.After)
	}
	return nil, nil
}
