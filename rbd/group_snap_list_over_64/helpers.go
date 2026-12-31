package group_snap_list_over_64

import (
	"fmt"
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const group = "tc-group/group"

func createSnapshot(lab *harness.Lab, i int) {
	lab.T.Helper()
	lab.Exec("rbd", "group", "snap", "create", group+"@"+snapshot(i))
}

func snapshot(i int) string { return fmt.Sprintf("snap-%02d", i) }

func listSnapshots(lab *harness.Lab) []string {
	lab.T.Helper()
	var list []string
	for _, s := range harness.Decode[[]struct {
		Name string `json:"snapshot"`
	}](lab.T, lab.Exec("rbd", "group", "snap", "ls", group, "--format", "json")) {
		list = append(list, s.Name)
	}
	lab.T.Logf("the list has %d entries with %d names", len(list), names(list))
	return list
}

// names counts the different names in the list.
func names(list []string) int {
	return len(slices.Compact(slices.Sorted(slices.Values(list))))
}

// complete tells whether the list has each of the first n snapshots once.
func complete(list []string, n int) bool {
	for i := range n {
		if !slices.Contains(list, snapshot(i)) {
			return false
		}
	}
	return len(list) == n
}

func requireComplete(t *testing.T, list []string, n int) {
	t.Helper()
	if !complete(list, n) {
		t.Fatalf("control not established: the list of %d snapshots has %d entries with %d names", n, len(list), names(list))
	}
}
