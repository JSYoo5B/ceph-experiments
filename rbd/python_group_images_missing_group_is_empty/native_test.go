package python_group_images_missing_group_is_empty_test

import (
	_ "embed"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const pool = "tc-pool"

//go:embed list_images.py
var listImages string

// TestMissingGroup reports whether a missing group looks like an empty one.
func TestMissingGroup(t *testing.T) {
	// Given a pool with one empty group.
	lab := harness.Start(t)
	lab.Exec("rbd", "group", "create", pool+"/tc-group")
	if o, printed := list(t, lab, "tc-group"); o != empty || printed != "" {
		t.Fatalf("control not established: an existing group: %+v, rbd prints %q", o, printed)
	}

	// When a client lists the images of a group that does not exist.
	o, _ := list(t, lab, "tc-missing")

	// Then an affected version returns an empty list, and a fixed one returns an error.
	lab.Report(judge(o))
}

// list lists the images of a group with both clients. It also returns what rbd prints,
// which has the log of librbd for a missing group.
func list(t *testing.T, lab *harness.Lab, group string) (observation, string) {
	t.Helper()
	code, output, err := harness.ExecCombined(lab.Ctx, lab.Client, "rbd", "group", "image", "list", pool+"/"+group)
	if err != nil {
		t.Fatal(err)
	}
	o := observation{Python: strings.TrimSpace(lab.Python(listImages, pool, group)), Exit: code}
	t.Logf("%s: %+v, rbd prints %q", group, o, output)
	return o, strings.TrimSpace(string(output))
}
