package rbd_schedule_remove_test

import "testing"

func TestJudge(t *testing.T) {
	old, fixed := []int{0, 0, 22, 22}, []int{22, 22, 22, 22}
	for _, tc := range []struct {
		name          string
		trash, mirror []int
		count         int
		invalid       bool
	}{
		{"accepted", old, old, 4, false},
		{"refused", fixed, fixed, 0, false},
		{"missing", fixed, nil, 0, true},
		{"unexpected exit", []int{1, 22, 22, 22}, fixed, 0, true},
		{"present accepted", old, []int{0, 0, 22, 0}, 0, true},
		{"mixed arguments", []int{0, 22, 22, 22}, old, 0, true},
		{"mixed handlers", fixed, old, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := judge(map[string][]int{"trash purge": tc.trash, "mirror snapshot": tc.mirror})
			if len(got) != tc.count || (err != nil) != tc.invalid {
				t.Fatalf("%v, %v", got, err)
			}
		})
	}
}
