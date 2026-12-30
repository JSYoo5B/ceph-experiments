package pybind_writeop_zero_swapped_test

import (
	"fmt"
	"slices"
)

// zeros is a range of zeros: its offset and its length.
type zeros [2]int

// object has the ranges of zeros in an object before and after the call.
type object struct {
	Before, After []zeros
}

// judge returns the symptom that the first object has zeros in the range with
// swapped offset and length. The second one has equal numbers.
func judge(objects []object) ([]string, error) {
	if len(objects) != 2 || len(objects[0].Before) > 0 || len(objects[1].Before) > 0 || !slices.Equal(objects[1].After, []zeros{{8192, 8192}}) {
		return nil, fmt.Errorf("control not established: %+v", objects)
	}
	switch got := objects[0].After; {
	case slices.Equal(got, []zeros{{4096, 32768}}):
		return []string{"WriteOp.zero swaps the offset and the length"}, nil
	case !slices.Equal(got, []zeros{{32768, 4096}}):
		return nil, fmt.Errorf("the object has zeros in %v", got)
	}
	return nil, nil
}
