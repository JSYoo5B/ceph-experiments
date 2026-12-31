package dangling_symlink_create

import (
	_ "embed"
	"maps"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// The defect is in libcephfs, so the operations have to go through it. A mount with the
// kernel or ceph-fuse resolves the last component itself.
var (
	//go:embed make_directories.py
	makeDirectoriesProgram string
	//go:embed create_at_name.py
	createProgram string
	//go:embed read_directories.py
	readDirectoriesProgram string
)

// symlinkText is the target of the symlinks that the operation "symlink" makes.
const symlinkText = "made-by-the-case"

// entry is what lstat and readlink report of one name. An empty Type means that the name
// does not exist.
type entry struct {
	Type   string `json:"type"`
	Inode  uint64 `json:"inode"`
	Target string `json:"target"`
}

// attempt is one operation: its error, if any, and what the name and "there/absent" were
// before.
type attempt struct {
	NameBefore   entry  `json:"name_before"`
	AbsentBefore entry  `json:"absent_before"`
	Error        string `json:"error"`
}

// directory is what a client that was mounted after the operation finds in its directory.
// There has the names in "there", and Absent is "there/absent".
type directory struct {
	Name   entry    `json:"name"`
	Source entry    `json:"source"`
	Kept   entry    `json:"kept"`
	Absent entry    `json:"absent"`
	There  []string `json:"there"`
}

// root returns the directory of the case, which is named after it.
func root(lab *harness.Lab) string { return "/" + path.Base(lab.T.Name()) }

func makeDirectories(lab *harness.Lab, atName, target string, operations []string) {
	lab.T.Helper()
	lab.Python(makeDirectoriesProgram, append([]string{lab.FS.FilesystemName, root(lab), atName, target}, operations...)...)
}

// createAtName runs each operation at the new name with one client.
func createAtName(lab *harness.Lab, operations []string) map[string]attempt {
	lab.T.Helper()
	out := lab.Python(createProgram, append([]string{lab.FS.FilesystemName, root(lab), symlinkText}, operations...)...)
	lab.T.Logf("operations: %s", out)
	return harness.Decode[map[string]attempt](lab.T, out)
}

func readDirectories(lab *harness.Lab, operations []string) map[string]directory {
	lab.T.Helper()
	out := lab.Python(readDirectoriesProgram, append([]string{lab.FS.FilesystemName, root(lab)}, operations...)...)
	lab.T.Logf("directories afterwards: %s", out)
	return harness.Decode[map[string]directory](lab.T, out)
}

// requireAtName requires that every operation has found at the name what the case put
// there, and nothing at "there/absent".
func requireAtName(lab *harness.Lab, attempts map[string]attempt, atName, target string) {
	lab.T.Helper()
	for operation, a := range attempts {
		want := entry{Type: atName, Inode: a.NameBefore.Inode, Target: strings.ReplaceAll(target, "%s", root(lab)+"/"+operation)}
		if atName == "nothing" {
			want = entry{}
		}
		if a.NameBefore != want || a.AbsentBefore != (entry{}) {
			lab.T.Fatalf("condition not established: before %s the name is %+v, want %+v, and the missing file is %+v", operation, a.NameBefore, want, a.AbsentBefore)
		}
	}
}

// outcome is what an operation did.
type outcome string

const (
	// created is a success with the entry at the new name.
	created outcome = "created"
	// refused is EEXIST without a change.
	refused outcome = "refused"
	// followed is a success with the entry at "there/absent", the target of the symlink at
	// the new name, which has not changed.
	followed outcome = "followed the symlink"
	// other is anything else, such as another error or an entry that the operation does
	// not make.
	other outcome = "other"
)

// classify returns the names of the operations by their outcome.
func classify(lab *harness.Lab, attempts map[string]attempt, directories map[string]directory) map[outcome][]string {
	lab.T.Helper()
	outcomes := map[outcome][]string{}
	for _, operation := range slices.Sorted(maps.Keys(attempts)) {
		o := outcomeOf(operation, attempts[operation], directories[operation])
		outcomes[o] = append(outcomes[o], operation)
	}
	return outcomes
}

func outcomeOf(operation string, a attempt, after directory) outcome {
	if after.Kept.Type != "file" || after.Source.Type != "file" {
		return other
	}
	nothingAtTarget := after.Absent == entry{} && len(after.There) == 0
	switch {
	case a.Error == "" && a.NameBefore == entry{} && after.made(operation, after.Name) && nothingAtTarget:
		return created
	case a.Error == "EEXIST" && a.NameBefore != entry{} && after.Name == a.NameBefore && nothingAtTarget:
		return refused
	case a.Error == "" && a.NameBefore.Type == "symlink" && after.Name == a.NameBefore &&
		after.made(operation, after.Absent) && slices.Equal(after.There, []string{"absent"}):
		return followed
	}
	return other
}

// made reports whether e is what the operation makes. A hard link has the inode of
// "source", and a symlink has the text that the operation was given. A directory and a node
// carry nothing else of the call that made them.
func (d directory) made(operation string, e entry) bool {
	switch operation {
	case "link":
		return e.Type == "file" && e.Inode == d.Source.Inode
	case "symlink":
		return e.Type == "symlink" && e.Target == symlinkText
	case "mkdir":
		return e.Type == "directory"
	case "mknod":
		return e.Type == "file"
	}
	return false
}

func requireOutcome(t *testing.T, outcomes map[outcome][]string, want outcome, operations int) {
	t.Helper()
	if len(outcomes) != 1 || len(outcomes[want]) != operations {
		t.Fatalf("control not established: the operations by their outcome are %q, want %q for all %d", outcomes, want, operations)
	}
}
