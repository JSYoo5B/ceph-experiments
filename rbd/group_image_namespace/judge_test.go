package group_image_namespace_test

import (
	"fmt"
	"reflect"
)

// The named group is listed first. Remove starts with both groups full,
// so its surviving membership identifies the untouched group.
func judgeMembership(groups [][][]string, operation string) ([]string, error) {
	named := [][][]string{{{"group-ns", "selected", "flags-img"}}, {}}
	fallback := [][][]string{{}, {{"group-ns", "", "flags-img"}}}
	switch operation {
	case "remove":
		named, fallback = fallback, named
	case "add":
	default:
		return nil, fmt.Errorf("unknown operation %q", operation)
	}
	switch {
	case reflect.DeepEqual(groups, named):
		return nil, nil
	case reflect.DeepEqual(groups, fallback):
		return []string{operation + " changed only the default group"}, nil
	default:
		return nil, fmt.Errorf("unexpected membership after %s: %#v", operation, groups)
	}
}
