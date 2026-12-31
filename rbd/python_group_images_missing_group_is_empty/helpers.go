package python_group_images_missing_group_is_empty

import (
	_ "embed"
	"strings"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const pool = "tc-pool"

//go:embed list_images.py
var listProgram string

// listInPython returns the number of images of the group, such as "0 images", or "missing" if
// the binding raises the exception for a missing object.
func listInPython(lab *harness.Lab, group string) string {
	lab.T.Helper()
	got := lab.Python(listProgram, pool, group)
	lab.T.Logf("%s in Python: %s", group, got)
	return got
}

// listWithRBD returns the exit code of rbd and what it prints, which has the log of librbd.
func listWithRBD(lab *harness.Lab, group string) (int, string) {
	lab.T.Helper()
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Client, "rbd", "group", "image", "list", pool+"/"+group)
	if err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("%s with rbd: exit code %d: %s", group, code, out)
	return code, strings.TrimSpace(string(out))
}

// requireEmptyGroup requires that both clients find the group and no image in it.
func requireEmptyGroup(lab *harness.Lab, group string) {
	lab.T.Helper()
	got := listInPython(lab, group)
	exit, printed := listWithRBD(lab, group)
	if got != "0 images" || exit != 0 || printed != "" {
		lab.T.Fatalf("control not established: an existing group: %q in Python, exit code %d of rbd: %s", got, exit, printed)
	}
}
