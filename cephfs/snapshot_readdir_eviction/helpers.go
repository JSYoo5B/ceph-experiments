package snapshot_readdir_eviction

import (
	_ "embed"
	"fmt"
	"path"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// The filesystem is not mounted in the container, so all access to it needs libcephfs. The
// defect is in this library too.
var (
	//go:embed make_directory.py
	makeDirectoryProgram string
	//go:embed make_files.py
	makeFilesProgram string
	//go:embed remove_files.py
	removeFilesProgram string
	//go:embed list_snapshot_across_lookups.py
	listSnapshotProgram string
)

// makeRoot makes the directory of the case, which is named after it.
func makeRoot(lab *harness.Lab) string {
	lab.T.Helper()
	root := "/" + path.Base(lab.T.Name())
	lab.Python(makeDirectoryProgram, lab.FS.FilesystemName, root)
	return root
}

// makeSnapshot makes a snapshot of the directory, which is a directory in its ".snap".
func makeSnapshot(lab *harness.Lab, directory, name string) {
	lab.T.Helper()
	lab.Python(makeDirectoryProgram, lab.FS.FilesystemName, directory+"/.snap/"+name)
}

// makeFiles makes empty files with the names of fileNames, and the directory if it does not
// exist.
func makeFiles(lab *harness.Lab, directory, prefix string, count int) {
	lab.T.Helper()
	lab.Python(makeFilesProgram, lab.FS.FilesystemName, directory, prefix, fmt.Sprint(count))
}

func removeFiles(lab *harness.Lab, directory, prefix string, count int) {
	lab.T.Helper()
	lab.Python(removeFilesProgram, lab.FS.FilesystemName, directory, prefix, fmt.Sprint(count))
}

// fileNames returns the names of the files that makeFiles makes.
func fileNames(prefix string, count int) []string {
	names := make([]string, count)
	for i := range names {
		names[i] = fmt.Sprintf("%s%04d", prefix, i)
	}
	return names
}

// listing is what the client saw.
type listing struct {
	CacheSize int `json:"cache_size"`
	// First is the number of names before the lookups, and Lookups the number of these.
	First   int `json:"first"`
	Lookups int `json:"lookups"`
	// Names are those of the snapshot in the order in which the client read them, and Live
	// those of the live directory.
	Names []string `json:"names"`
	Live  []string `json:"live"`
	// Requests counts the readdir requests that the client sent for the handle, and
	// OutsideSnapshot those of them whose path does not name the snapshot.
	Requests        int `json:"requests"`
	OutsideSnapshot int `json:"outside_snapshot"`
	// Dropped tells whether the client dropped its cache entry of the snapshot between the
	// first names and the others.
	Dropped bool `json:"dropped"`
	// Evidence has some lines of the client log about the last two.
	Evidence []string `json:"evidence"`
}

// listSnapshotAcrossLookups lists the snapshot of root/dir with a new client that reads the
// first names, looks up files of root/other and waits before it reads on.
func listSnapshotAcrossLookups(lab *harness.Lab, root, snapshot string, cacheSize, first, lookups int, wait time.Duration) listing {
	lab.T.Helper()
	var got listing
	limits := harness.PythonLimits{Timeout: 5 * time.Minute, MaxStdout: 4 << 20}
	if _, err := lab.RunPythonLimited(lab.Ctx, limits, &got, listSnapshotProgram, lab.FS.FilesystemName, root+"/dir", snapshot,
		root+"/other", "other-", fmt.Sprint(cacheSize), fmt.Sprint(first), fmt.Sprint(lookups), fmt.Sprint(wait.Seconds())); err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("a cache of %d entries, %d names of the snapshot, %d of the live directory; the snapshot was dropped from the cache: %t; %d readdir requests, %d of them outside the snapshot; client log: %q",
		got.CacheSize, len(got.Names), len(got.Live), got.Dropped, got.Requests, got.OutsideSnapshot, got.Evidence)
	return got
}

// requireSteps requires that the client read this number of names, looked up this number of
// files and needed more than one readdir request.
func requireSteps(t *testing.T, l listing, first, lookups int) {
	t.Helper()
	if l.First != first || len(l.Names) < first || l.Lookups != lookups || l.Requests < 2 {
		t.Fatalf("condition not established: the client read %d names, looked up %d files and sent %d readdir requests, want %d, %d and at least 2",
			l.First, l.Lookups, l.Requests, first, lookups)
	}
}

func requireSnapshotCached(t *testing.T, l listing, files int) {
	t.Helper()
	if l.CacheSize < files || l.Dropped {
		t.Fatalf("condition not established: the client has a cache of %d entries for %d files and dropped the snapshot: %t", l.CacheSize, files, l.Dropped)
	}
}

func requireSnapshotDropped(t *testing.T, l listing, cacheSize int) {
	t.Helper()
	if l.CacheSize != cacheSize || !l.Dropped {
		t.Fatalf("condition not established: the client has a cache of %d entries, want %d, and dropped the snapshot: %t", l.CacheSize, cacheSize, l.Dropped)
	}
}

func requireSame(t *testing.T, what string, c comparison) {
	t.Helper()
	if !c.same() {
		t.Fatalf("control not established: the listing of %s: %+v", what, c)
	}
}

// comparison counts how a listing differs from the names that it should have.
type comparison struct {
	// Missing is the number of names that are not listed, and Twice that of the names that
	// are listed more than once.
	Missing, Twice int
	// Other is the number of names from the other state of the directory, and Unknown that
	// of the names from neither.
	Other, Unknown int
}

// compare compares the listed names with those that a directory should have. other has the
// names of its other state.
func compare(got, want, other []string) comparison {
	var c comparison
	seen := map[string]int{}
	for _, name := range got {
		seen[name]++
	}
	for _, name := range want {
		switch {
		case seen[name] == 0:
			c.Missing++
		case seen[name] > 1:
			c.Twice++
		}
		delete(seen, name)
	}
	for _, name := range other {
		if seen[name] > 0 {
			c.Other++
			delete(seen, name)
		}
	}
	c.Unknown = len(seen)
	return c
}

func (c comparison) same() bool { return c == comparison{} }

// onlyWanted reports whether the listed names are different ones that the directory should
// have, maybe not all of them.
func (c comparison) onlyWanted() bool { return c == comparison{Missing: c.Missing} }
