package namer_prints_name_for_missing_device

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const helper = "/usr/bin/ceph-rbdnamer"

// makeDevice makes the files that the kernel has for a mapped snapshot.
func makeDevice(lab *harness.Lab, directory, pool, image, snapshot string) {
	lab.T.Helper()
	lab.Exec("sh", "-ec", `mkdir -p "$0"; echo "$1" >"$0/pool"; echo "$2" >"$0/name"; echo "$3" >"$0/current_snap"`, directory, pool, image, snapshot)
}

// copyHelper makes a copy of the helper that looks for devices in the directory.
func copyHelper(lab *harness.Lab, path, directory string) {
	lab.T.Helper()
	lab.Exec("sh", "-ec", `sed "s#/sys/devices/rbd#$2#g" "$0" >"$1"`, helper, path, directory)
}

// answer has the exit code of the helper and its standard output.
type answer struct {
	Exit   int
	Output string
}

func runHelper(lab *harness.Lab, program, device string) answer {
	lab.T.Helper()
	code, output, err := harness.ExecCombined(lab.Ctx, lab.Client, "sh", "-c", `sh "$0" "$1" 2>/dev/null`, program, device)
	if err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("%s %s: exit code %d, %q", program, device, code, output)
	return answer{Exit: code, Output: string(output)}
}

func requireName(t *testing.T, a answer, name string) {
	t.Helper()
	if a != (answer{Output: name}) {
		t.Fatalf("control not established: a mapped snapshot: %+v, want the name %s", a, name)
	}
}
