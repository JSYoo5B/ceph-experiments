package readdir_skips_name_at_fragment_boundary_test

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

//go:embed files.py
var files string

// boundary is a name whose hash is boundaryHash, the middle of all hashes. When the MDS
// splits a directory, a fragment starts there. No other name has a hash below it, so the
// fragments before it are empty.
const (
	boundary     = "f3334831"
	boundaryHash = 0x800000
)

var others = []string{
	"f0", "f1", "f2", "f3", "f4", "f5", "f7", "f9", "f10", "f11",
	"f12", "f15", "f16", "f18", "f19", "f20", "f22", "f23", "f24", "f25",
}

// TestListing reports whether a listing skips the name at the start of a fragment.
func TestListing(t *testing.T) {
	// Given a directory in one fragment, of which a new client lists all names.
	lab := harness.Start(t)
	create(lab, "/whole")
	if symptoms, err := judge(list(t, lab, "/whole"), boundary, others); err != nil || len(symptoms) > 0 {
		t.Fatalf("control not established: the directory in one fragment: %q, %v", symptoms, err)
	}

	// When the MDS has split another directory with the same names, and a new client lists it.
	lab.Exec("ceph", "config", "set", "mds", "mds_bal_split_size", "3")
	lab.Exec("ceph", "config", "set", "mds", "mds_bal_merge_size", "0")
	create(lab, "/split")
	waitSplit(t, lab, "/split")
	l := list(t, lab, "/split")

	// Then an affected client skips the name at the boundary, and a fixed one has all names.
	lab.Report(judge(l, boundary, others))
}

func create(lab *harness.Lab, directory string) {
	lab.T.Helper()
	lab.Python(files, append([]string{lab.FS.FilesystemName, "create", directory, boundary}, others...)...)
}

// list takes a snapshot of the directory and lists both with a new client.
func list(t *testing.T, lab *harness.Lab, directory string) listing {
	t.Helper()
	lab.Python(files, lab.FS.FilesystemName, "snapshot", directory)
	l := harness.Decode[listing](t, lab.Python(files, lab.FS.FilesystemName, "list", directory))
	t.Logf("%s: %+v", directory, l)
	return l
}

// waitSplit waits until a fragment of the directory starts at the boundary.
func waitSplit(t *testing.T, lab *harness.Lab, directory string) {
	t.Helper()
	polled, err := harness.Poll(lab.Ctx, 2*time.Minute, 30*time.Second, 2*time.Second, func(ctx context.Context) ([]fragment, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.Client, "sh", "-c", `exec "$0" "$@" 2>/dev/null`,
			"ceph", "tell", "mds."+lab.FS.FilesystemName+":0", "dirfrag", "ls", directory, "--format", "json")
		if err != nil {
			return nil, false, err
		}
		if code != 0 {
			return nil, false, fmt.Errorf("exit code %d: %s", code, out)
		}
		var fragments []fragment
		if err := json.Unmarshal(out, &fragments); err != nil {
			return nil, false, fmt.Errorf("%w: %s", err, out)
		}
		return fragments, startsAt(fragments, boundaryHash), nil
	})
	if err != nil {
		t.Fatalf("condition not established: the directory is not split: %v", err)
	}
	t.Logf("fragments of %s: %+v", directory, polled)
}
