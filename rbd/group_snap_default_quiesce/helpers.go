package group_snap_default_quiesce

import (
	_ "embed"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	pool     = "snap-mode"
	snapshot = "snapshot"
)

// snapshotProgram uses the C API. The rbd command cannot watch for quiesce requests, and it
// passes flags of its own for a snapshot.
//
//go:embed snapshot_watched_image.py
var snapshotProgram string

func namesOfCase(lab *harness.Lab) (group, image string) {
	name := path.Base(lab.T.Name())
	return name + "-group", name + "-image"
}

// snapshotWatchedImage creates a snapshot of the image or of the group and returns the
// callbacks of the client that watches the image, in their order.
func snapshotWatchedImage(lab *harness.Lab, group, image, target, mode string) []string {
	lab.T.Helper()
	name := map[string]string{"image": image, "group": group}[target]
	out := lab.Python(snapshotProgram, pool, image, target, name, snapshot, mode)
	lab.T.Logf("callbacks: %s", out)
	events := harness.Decode[[]string](lab.T, out)
	if events == nil {
		lab.T.Fatal("the program has not printed a list of callbacks")
	}
	return events
}

func requireSnapshot(lab *harness.Lab, group, image, target string) {
	lab.T.Helper()
	list := []string{"rbd", "snap", "list", pool + "/" + image}
	if target == "group" {
		list = []string{"rbd", "group", "snap", "list", pool + "/" + group}
	}
	if out := lab.Exec(list...); !slices.Contains(strings.Fields(out), snapshot) {
		lab.T.Fatalf("condition not established: the %s has no snapshot: %s", target, out)
	}
}

func requireEvents(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("control not established: the client has the callbacks %q, want %q", got, want)
	}
}
