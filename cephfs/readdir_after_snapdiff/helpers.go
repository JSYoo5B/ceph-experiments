package readdir_after_snapdiff

import (
	_ "embed"
	"path"
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// The defect is in libcephfs, so the listings have to go through it. The filesystem is not
// mounted in the container either.
var (
	//go:embed create_files.py
	createFilesProgram string
	//go:embed create_snapshot.py
	createSnapshotProgram string
	//go:embed write_file.py
	writeFileProgram string
	//go:embed list_directory.py
	listDirectoryProgram string
	//go:embed list_diff_and_list_again.py
	listDiffAndListAgainProgram string
)

// caseDirectory returns the directory of the case, which is named after it.
func caseDirectory(lab *harness.Lab) string { return "/" + path.Base(lab.T.Name()) }

// createFiles creates the parent with the directory and empty files in the latter.
func createFiles(lab *harness.Lab, parent, directory string, names []string) {
	lab.T.Helper()
	lab.Python(createFilesProgram, append([]string{lab.FS.FilesystemName, parent, directory}, names...)...)
}

func createSnapshot(lab *harness.Lab, directory, name string) {
	lab.T.Helper()
	lab.Python(createSnapshotProgram, lab.FS.FilesystemName, directory, name)
}

func writeFile(lab *harness.Lab, path, content string) {
	lab.T.Helper()
	lab.Python(writeFileProgram, lab.FS.FilesystemName, path, content)
}

// diffEntry is one entry of a snapdiff: the name and the snapshot that its state belongs to.
type diffEntry struct {
	Name string `json:"name"`
	Snap uint64 `json:"snap"`
}

// observation is what one client reads: the listing of the newer snapshot, the snapdiff
// between the two, and the listing of the newer snapshot again.
type observation struct {
	Before []dirEntry  `json:"before"`
	Diff   []diffEntry `json:"diff"`
	After  []dirEntry  `json:"after"`
}

func listDiffAndListAgain(lab *harness.Lab, parent, directory, older, newer string) observation {
	lab.T.Helper()
	got := harness.Decode[observation](lab.T, lab.Python(listDiffAndListAgainProgram, lab.FS.FilesystemName, parent, directory, older, newer))
	lab.T.Logf("first listing %s, snapdiff %+v, second listing %s", positions(got.Before), got.Diff, positions(got.After))
	return got
}

func listWithNewClient(lab *harness.Lab, directory string) []dirEntry {
	lab.T.Helper()
	got := harness.Decode[[]dirEntry](lab.T, lab.Python(listDirectoryProgram, lab.FS.FilesystemName, directory))
	lab.T.Logf("listing of a new client %s", positions(got))
	return got
}

func namesOf(entries []dirEntry) []string {
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name
	}
	return names
}

// sameNames reports whether got has each of the names once and no other.
func sameNames(got, names []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(names)))
}

func requireListing(t *testing.T, entries []dirEntry, names []string) {
	t.Helper()
	if !sameNames(namesOf(entries), names) {
		t.Fatalf("condition not established: the first listing of a client is %s, want %q", positions(entries), names)
	}
}

func requireListingAgain(t *testing.T, entries []dirEntry, names []string) {
	t.Helper()
	if !sameNames(namesOf(entries), names) {
		t.Fatalf("control not established: the second listing with different hashes is %s, want %q", positions(entries), names)
	}
}

// requireDiff requires that the snapdiff has the changed file and no other. It may have both
// states of the file.
func requireDiff(t *testing.T, diff []diffEntry, changed string) {
	t.Helper()
	if len(diff) == 0 || slices.ContainsFunc(diff, func(e diffEntry) bool { return e.Name != changed }) {
		t.Fatalf("condition not established: the snapdiff has %+v, want only %s", diff, changed)
	}
}

func requireHashes(t *testing.T, entries []dirEntry, same bool, changed string) {
	t.Helper()
	if err := checkHashes(entries, same, changed); err != nil {
		t.Fatalf("condition not established: %v", err)
	}
}
