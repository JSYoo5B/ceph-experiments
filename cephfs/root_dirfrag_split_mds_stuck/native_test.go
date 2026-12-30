package root_dirfrag_split_mds_stuck_test

import (
	_ "embed"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/cephfs"
)

// files is the number of files that files.py makes.
const files = 20

//go:embed files.py
var filesProgram string

// TestRestartAfterRootSplit reports whether an MDS cannot start any more after
// the root directory was split into fragments.
func TestRestartAfterRootSplit(t *testing.T) {
	// Given a filesystem with files whose MDS comes back after a restart, also if
	// a directory below the root was split.
	lab := harness.Start(t)
	// The MDS merges small fragments again after a few seconds.
	lab.Exec("ceph", "config", "set", "mds", "mds_bal_merge_size", "0")
	if found := strings.TrimSpace(lab.Python(filesProgram, lab.FS.FilesystemName, "make")); found != "20" {
		t.Fatalf("condition not established: %s of %d files have their data", found, files)
	}
	if s := restart(t, lab); s != healthy {
		t.Fatalf("control not established: a restart without a split: %+v", s)
	}
	if n := split(t, lab, "/dir"); n != 2 {
		t.Fatalf("control not established: /dir has %d fragments after its split", n)
	}
	if s := restart(t, lab); s != healthy {
		t.Fatalf("control not established: a restart after the split of /dir: %+v", s)
	}

	// When the root directory is split and the MDS starts again.
	fragments := split(t, lab, "/")
	s := restart(t, lab)

	// Then the MDS of an affected version looks for the root as one fragment, whose
	// object the split has removed, and marks the rank as damaged. A fixed one has
	// refused the split.
	lab.Report(judge(fragments, s))
}

// split asks the MDS to split the directory at path, flushes its journal and
// returns the number of fragments. The MDS answers the same whether it splits a
// directory or not.
func split(t *testing.T, lab *harness.Lab, path string) int {
	t.Helper()
	rank := "mds." + lab.FS.FilesystemName + ":0"
	t.Log(lab.Exec("ceph", "tell", rank, "dirfrag", "split", path, "0/0", "1"))
	// The split goes on after the answer.
	time.Sleep(10 * time.Second)
	out := lab.Exec("ceph", "tell", rank, "dirfrag", "ls", path)
	t.Logf("fragments of %s: %s", path, out)
	lab.Exec("ceph", "tell", rank, "flush", "journal")
	return len(harness.Decode[[]struct{}](t, out))
}

// restart restarts the MDS and waits at most three minutes until it is active or
// its rank is damaged. If it is active, the files are read again.
func restart(t *testing.T, lab *harness.Lab) state {
	t.Helper()
	daemons := lab.FS.MDSs()
	if len(daemons) != 1 {
		t.Fatalf("got %d MDSs, want 1", len(daemons))
	}
	timeout := 30 * time.Second
	if err := daemons[0].Stop(lab.Ctx, &timeout); err != nil {
		t.Fatal(err)
	}
	// The monitors must not take the state of the old process for the new one.
	lab.Exec("ceph", "mds", "fail", lab.FS.FilesystemName+":0")
	before := len(readLog(t, lab, daemons[0]))
	if err := daemons[0].Start(lab.Ctx); err != nil {
		t.Fatal(err)
	}
	var s state
	start := time.Now()
	for time.Since(start) < 3*time.Minute && s.Rank != "up:active" && s.Rank != damaged {
		time.Sleep(2 * time.Second)
		s.Rank = "none"
		fs := harness.Decode[struct {
			Map struct {
				Damaged []int `json:"damaged"`
				Info    map[string]struct {
					Rank  int    `json:"rank"`
					State string `json:"state"`
				} `json:"info"`
			} `json:"mdsmap"`
		}](t, lab.Exec("ceph", "fs", "get", lab.FS.FilesystemName, "--format", "json")).Map
		if slices.Contains(fs.Damaged, 0) {
			s.Rank = damaged
		}
		for _, mds := range fs.Info {
			if mds.Rank == 0 {
				s.Rank = mds.State
			}
		}
	}
	if s.Rank == "up:active" {
		s.Files = strings.TrimSpace(lab.Python(filesProgram, lab.FS.FilesystemName, "list")) == "20"
	}
	s.Missing = strings.Contains(readLog(t, lab, daemons[0])[before:], missingRoot)
	t.Logf("%s after the start: %+v", time.Since(start).Round(time.Second), s)
	return s
}

// readLog returns the log of the MDS from all its starts.
func readLog(t *testing.T, lab *harness.Lab, mds *cephfs.MDS) string {
	t.Helper()
	logs, err := mds.Logs(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	log, err := io.ReadAll(logs)
	if err := errors.Join(err, logs.Close()); err != nil {
		t.Fatal(err)
	}
	return string(log)
}
