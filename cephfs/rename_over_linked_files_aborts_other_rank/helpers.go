package rename_over_linked_files_aborts_other_rank

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// The filesystem is not mounted in the container, so all access to it needs libcephfs.
var (
	//go:embed make_directories.py
	makeDirectoriesProgram string
	//go:embed make_files.py
	makeFilesProgram string
	//go:embed rename_files.py
	renameFilesProgram string
	//go:embed read_files.py
	readFilesProgram string
)

// makeFiles makes the files of the test. It first waits until rank 1 has the directories /d/A
// and /d/B, so that rank 0 knows no name in them.
func makeFiles(lab *harness.Lab) {
	lab.T.Helper()
	lab.Python(makeDirectoriesProgram, lab.FS.FilesystemName)
	last, err := harness.Poll(lab.Ctx, 3*time.Minute, 30*time.Second, 2*time.Second, func(ctx context.Context) ([2][]string, bool, error) {
		var owned [2][]string
		for rank := range owned {
			owned[rank] = readSubtrees(ctx, lab, rank)
		}
		return owned, slices.Contains(owned[0], "/d/C") && slices.Contains(owned[1], "/d"), nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the ranks own %q: %v", last.Value, err)
	}
	lab.T.Logf("the ranks own %q", last.Value)
	lab.Python(makeFilesProgram, lab.FS.FilesystemName)
}

// readSubtrees returns the directories from which on the rank is responsible. It is empty if
// the rank does not answer.
func readSubtrees(ctx context.Context, lab *harness.Lab, rank int) []string {
	code, out, err := harness.ExecCombined(ctx, lab.Client, "sh", "-c", `exec "$0" "$@" 2>/dev/null`,
		"ceph", "tell", fmt.Sprintf("mds.%s:%d", lab.FS.FilesystemName, rank), "get", "subtrees")
	var subtrees []struct {
		Auth bool `json:"is_auth"`
		Dir  struct {
			Path string `json:"path"`
		} `json:"dir"`
	}
	if err != nil || code != 0 || json.Unmarshal(out, &subtrees) != nil {
		return nil
	}
	var owned []string
	for _, s := range subtrees {
		if s.Auth {
			owned = append(owned, s.Dir.Path)
		}
	}
	return owned
}

// renames has the renames, "first" and "second", that had returned after five seconds and at
// the end.
type renames struct{ Early, Returned []string }

// renameFiles renames both files. The journal of rank 1 is "sync" or "pause".
func renameFiles(lab *harness.Lab, journal string) renames {
	lab.T.Helper()
	r := harness.Decode[renames](lab.T, lab.Python(renameFilesProgram, lab.FS.FilesystemName, journal))
	lab.T.Logf("returned after five seconds: %q, at the end: %q", r.Early, r.Returned)
	return r
}

// requireRenamed requires that both names have the files that were renamed over them.
func requireRenamed(lab *harness.Lab, r renames) {
	lab.T.Helper()
	if !slices.Equal(r.Returned, []string{"first", "second"}) {
		lab.T.Fatalf("only these renames returned: %q", r.Returned)
	}
	type file struct {
		Content string
		Names   int
	}
	got := harness.Decode[map[string]file](lab.T, lab.Python(readFilesProgram, lab.FS.FilesystemName))
	if want := map[string]file{"/d/A/f": {"t", 1}, "/d/B/f-link": {"u", 2}}; !maps.Equal(got, want) {
		lab.T.Fatalf("after the renames got %+v, want %+v", got, want)
	}
}

// waitAborts returns the failed assertion of each MDS that ended. It gives them ten seconds.
func waitAborts(lab *harness.Lab) []string {
	lab.T.Helper()
	time.Sleep(10 * time.Second)
	var aborts []string
	for _, mds := range lab.FS.MDSs() {
		// ceph-mds is the first process of its container, so the container stops with it.
		state, err := mds.State(lab.Ctx)
		if err != nil {
			lab.T.Fatal(err)
		}
		if state.Running {
			continue
		}
		logs, err := mds.Logs(lab.Ctx)
		if err != nil {
			lab.T.Fatal(err)
		}
		log, err := io.ReadAll(logs)
		if err := errors.Join(err, logs.Close()); err != nil {
			lab.T.Fatal(err)
		}
		aborts = append(aborts, failedAssertion(string(log)))
	}
	lab.T.Logf("aborts: %q", aborts)
	return aborts
}

// linkAssertion is that of an MDS that gets the new file of a name and still has the old one.
const linkAssertion = "MDCache::handle_dentry_link: dnl->is_null()"

// failedAssertion returns the function and the condition of the first failed assertion in the
// log of a daemon. It is empty without one.
func failedAssertion(log string) string {
	before, after, found := strings.Cut(log, "FAILED ceph_assert(")
	if !found {
		return ""
	}
	condition, _, _ := strings.Cut(after, "\n")
	function := before[strings.LastIndex(before, "In function '")+1:]
	function, _, _ = strings.Cut(strings.TrimPrefix(function, "n function '"), "(")
	return function[strings.LastIndex(function, " ")+1:] + ": " + strings.TrimSuffix(strings.TrimSpace(condition), ")")
}
