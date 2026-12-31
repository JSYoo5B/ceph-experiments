package librados_remove_hangs_when_full

import (
	"bytes"
	_ "embed"
	"slices"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const pool = "small"

// removeProgram calls rados_remove, which the experiment is about.
//
//go:embed remove_object.py
var removeProgram string

// writeObject tells whether the write got an answer in 20 seconds. Any other failure ends
// the test.
func writeObject(lab *harness.Lab, name string) bool {
	lab.T.Helper()
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Client, "rados", "--rados_osd_op_timeout", "20", "--pool", pool, "put", name, "/etc/hostname")
	if err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("write %s: exit code %d: %s", name, code, out)
	if code != 0 && !bytes.Contains(out, []byte("(110) Connection timed out")) {
		lab.T.Fatalf("the write failed for another reason than a missing answer: exit code %d: %s", code, out)
	}
	return code == 0
}

// removeObject tells whether the removal got an answer in 20 seconds.
func removeObject(lab *harness.Lab, name string) bool {
	lab.T.Helper()
	answered := harness.Decode[bool](lab.T, lab.Python(removeProgram, pool, name))
	lab.T.Logf("remove %s: answered %t", name, answered)
	return answered
}

func objectExists(lab *harness.Lab, name string) bool {
	lab.T.Helper()
	names := strings.Fields(lab.Exec("rados", "--pool", pool, "ls"))
	lab.T.Logf("objects: %q", names)
	return slices.Contains(names, name)
}

func requireAnswer(t *testing.T, answered bool) {
	t.Helper()
	if !answered {
		t.Fatal("control not established: an operation got no answer before the pool was full")
	}
}

func requireNoAnswer(t *testing.T, answered bool) {
	t.Helper()
	if answered {
		t.Fatal("control not established: the full pool does not hold a write back")
	}
}

func requireObject(lab *harness.Lab, name string) {
	lab.T.Helper()
	if !objectExists(lab, name) {
		lab.T.Fatalf("condition not established: the object %s does not exist", name)
	}
}

func requireNoObject(lab *harness.Lab, name string) {
	lab.T.Helper()
	if objectExists(lab, name) {
		lab.T.Fatalf("control not established: the object %s exists", name)
	}
}
