package group_snap_late_complete

import (
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	pool   = "group-snap"
	einval = 22
)

// groupState is what a group has at one time.
type groupState struct {
	// Header has every key and value of the header object of the group. A snapshot has the
	// keys snapshot_<ID>, its record, and snap_order_<ID>, its place in the order.
	Header map[string]string
	// Listed are the sorted names that "rbd group snap ls" prints. ListError is its exit
	// code.
	Listed    []string
	ListError int
	// OnImage are the sorted names of the group snapshots that the image has.
	OnImage []string
}

func (s groupState) equal(o groupState) bool {
	return maps.Equal(s.Header, o.Header) && slices.Equal(s.Listed, o.Listed) && s.ListError == o.ListError && slices.Equal(s.OnImage, o.OnImage)
}

// headerWith returns the header with the record as an additional key.
func (s groupState) headerWith(r record) map[string]string {
	header := maps.Clone(s.Header)
	header[r.Key] = r.Value
	return header
}

// createGroupWithImage creates a group, which is named after the case, with one image.
func createGroupWithImage(lab *harness.Lab) string {
	lab.T.Helper()
	group := pool + "/" + path.Base(lab.T.Name())
	lab.Exec("rbd", "create", "--size", "4M", "--image-feature", "layering", imageOf(group))
	lab.Exec("rbd", "group", "create", group)
	lab.Exec("rbd", "group", "image", "add", group, imageOf(group))
	return group
}

func imageOf(group string) string { return group + "-image" }

func createSnapshot(lab *harness.Lab, group, name string) {
	lab.T.Helper()
	lab.Exec("rbd", "group", "snap", "create", group+"@"+name)
}

func removeSnapshot(lab *harness.Lab, group, name string) {
	lab.T.Helper()
	lab.Exec("rbd", "group", "snap", "rm", group+"@"+name)
}

func readGroup(lab *harness.Lab, group string) groupState {
	lab.T.Helper()
	s := groupState{Header: readHeader(lab, group)}
	s.Listed, s.ListError = listSnapshots(lab, group)
	for _, snapshot := range harness.Decode[[]struct {
		Namespace struct {
			Group string `json:"group"`
			Name  string `json:"group snap"`
		} `json:"namespace"`
	}](lab.T, lab.Exec("rbd", "snap", "ls", "--all", "--format", "json", imageOf(group))) {
		if snapshot.Namespace.Group != path.Base(group) {
			lab.T.Fatalf("the image has a snapshot of another group: %+v", snapshot)
		}
		s.OnImage = append(s.OnImage, snapshot.Namespace.Name)
	}
	slices.Sort(s.OnImage)
	lab.T.Logf("%s: listed %q (exit code %d), on the image %q, header keys %q", group, s.Listed, s.ListError, s.OnImage, slices.Sorted(maps.Keys(s.Header)))
	return s
}

// listSnapshots returns the sorted names of the complete snapshots and the exit code of the
// command.
func listSnapshots(lab *harness.Lab, group string) ([]string, int) {
	lab.T.Helper()
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Client, "sh", "-c", `exec "$0" "$@" 2>/dev/null`, "rbd", "group", "snap", "ls", group, "--format", "json")
	if err != nil {
		lab.T.Fatal(err)
	}
	if code != 0 {
		return nil, code
	}
	var snapshots []struct {
		Name  string `json:"snapshot"`
		State string `json:"state"`
	}
	if err := json.Unmarshal(out, &snapshots); err != nil {
		lab.T.Fatalf("%v: %s", err, out)
	}
	var names []string
	for _, s := range snapshots {
		if s.State != "complete" {
			lab.T.Fatalf("the snapshot %s is %s", s.Name, s.State)
		}
		names = append(names, s.Name)
	}
	slices.Sort(names)
	return names, 0
}

// requireSnapshots requires that the group and its image have exactly these snapshots.
func requireSnapshots(t *testing.T, s groupState, names ...string) {
	t.Helper()
	if err := checkSnapshots(s, names...); err != nil {
		t.Fatalf("condition not established: %v", err)
	}
}

func checkSnapshots(s groupState, names ...string) error {
	records, orders := 0, 0
	for key := range s.Header {
		if strings.HasPrefix(key, "snapshot_") {
			records++
		}
		if strings.HasPrefix(key, "snap_order_") {
			orders++
		}
	}
	if s.ListError != 0 || !slices.Equal(s.Listed, names) || !slices.Equal(s.OnImage, names) || records != len(names) || orders != len(names) {
		return fmt.Errorf("the group does not have exactly the snapshots %q: %+v", names, s)
	}
	return nil
}

func requireSame(t *testing.T, after, before groupState) {
	t.Helper()
	if !after.equal(before) {
		t.Fatalf("control not established: the record of an existing snapshot changed the group: %+v, before %+v", after, before)
	}
}

func requireSameImageSnapshots(t *testing.T, after, before groupState) {
	t.Helper()
	if !slices.Equal(after.OnImage, before.OnImage) {
		t.Fatalf("the late record changed the snapshots of the image: %q, before %q", after.OnImage, before.OnImage)
	}
}
