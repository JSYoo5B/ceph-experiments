package readdir_skips_name_at_fragment_boundary

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// The defect is in libcephfs, so the listing has to go through it. The filesystem is not
// mounted in the container either.
var (
	//go:embed create_files.py
	createFilesProgram string
	//go:embed create_snapshot.py
	createSnapshotProgram string
	//go:embed list_with_new_client.py
	listProgram string
)

func createFiles(lab *harness.Lab, directory string, names []string) {
	lab.T.Helper()
	lab.Python(createFilesProgram, append([]string{lab.FS.FilesystemName, directory}, names...)...)
}

func createSnapshot(lab *harness.Lab, directory, name string) {
	lab.T.Helper()
	lab.Python(createSnapshotProgram, lab.FS.FilesystemName, directory, name)
}

// listBoth lists two directories with one new client.
func listBoth(lab *harness.Lab, first, second string) (inFirst, inSecond []string) {
	lab.T.Helper()
	got := harness.Decode[[][]string](lab.T, lab.Python(listProgram, lab.FS.FilesystemName, first, second))
	if len(got) != 2 {
		lab.T.Fatalf("got %d listings, want 2", len(got))
	}
	lab.T.Logf("%s: %q, %s: %q", first, got[0], second, got[1])
	return got[0], got[1]
}

// sameNames reports whether got has each of the names once and no other.
func sameNames(got, names []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(names)))
}

func requireNames(t *testing.T, got, names []string) {
	t.Helper()
	if !sameNames(got, names) {
		t.Fatalf("control not established: the listing of a directory in one fragment: %q", got)
	}
}

// fragment is a part of a directory in the MDS. It has the names whose hash starts with
// the first Bits bits of Value.
type fragment struct {
	Value uint32 `json:"value"`
	Bits  int    `json:"bits"`
}

// startsAt reports whether a fragment other than the whole directory starts at the hash.
func startsAt(fragments []fragment, hash uint32) bool {
	return slices.ContainsFunc(fragments, func(f fragment) bool { return f.Bits > 0 && f.Value == hash })
}

// waitFragmentAt waits until a fragment of the directory starts at the hash.
func waitFragmentAt(lab *harness.Lab, directory string, hash uint32) {
	lab.T.Helper()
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
		return fragments, startsAt(fragments, hash), nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the directory is not split: %v", err)
	}
	lab.T.Logf("fragments of %s: %+v", directory, polled)
}
