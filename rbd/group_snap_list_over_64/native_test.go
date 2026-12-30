package group_snap_list_over_64_test

import (
	"fmt"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const group = "tc-group/group"

// TestGroupSnapList reports whether the list of more than 64 group snapshots repeats
// the first ones.
func TestGroupSnapList(t *testing.T) {
	// Given a group with 64 snapshots, which are listed right.
	lab := harness.Start(t)
	lab.Exec("rbd", "create", "--size", "4M", "tc-group/image")
	lab.Exec("rbd", "group", "create", group)
	lab.Exec("rbd", "group", "image", "add", group, "tc-group/image")
	for i := range chunk {
		createSnapshot(lab, i)
	}
	full := list(t, lab)

	// When the group gets one more snapshot.
	createSnapshot(lab, chunk)
	more := list(t, lab)

	// Then an affected OSD returns the first 64 several times, and a fixed one all
	// snapshots once.
	lab.Report(judge(full, more))
}

func createSnapshot(lab *harness.Lab, i int) {
	lab.T.Helper()
	lab.Exec("rbd", "group", "snap", "create", group+"@"+snapshot(i))
}

func list(t *testing.T, lab *harness.Lab) []string {
	t.Helper()
	var names []string
	for _, s := range harness.Decode[[]struct {
		Name string `json:"snapshot"`
	}](t, lab.Exec("rbd", "group", "snap", "ls", group, "--format", "json")) {
		names = append(names, s.Name)
	}
	t.Logf("the list has %d entries with %d names", len(names), len(count(names)))
	return names
}

func snapshot(i int) string { return fmt.Sprintf("snap-%02d", i) }
