package group_image_namespace_test

import "testing"

func TestJudgeMembership(t *testing.T) {
	named := [][]string{{"group-ns", "selected", "flags-img"}}
	fallback := [][]string{{"group-ns", "", "flags-img"}}
	empty := [][]string{}
	for _, op := range []string{"add", "remove"} {
		for _, tc := range []struct {
			groups              [][][]string
			reproduced, invalid bool
		}{
			{[][][]string{named, empty}, op == "remove", false},
			{[][][]string{empty, fallback}, op == "add", false},
			{[][][]string{named, fallback}, false, true},
			{[][][]string{empty, empty}, false, true},
			{[][][]string{fallback, empty}, false, true},
			{[][][]string{nil, fallback}, false, true},
			{nil, false, true},
		} {
			got, err := judgeMembership(tc.groups, op)
			if (err != nil) != tc.invalid || (len(got) > 0) != tc.reproduced {
				t.Errorf("%s %#v: %v, %v", op, tc.groups, got, err)
			}
		}
	}
}
