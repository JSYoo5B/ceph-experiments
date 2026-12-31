package root_dirfrag_split_mds_stuck

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/cephfs"
)

// restarted is what an MDS shows after its restart.
type restarted struct {
	// Rank is the state of rank 0 in the MDS map, "damaged" if the map has it as such, or
	// "none" if no MDS holds it.
	Rank string
	// RootMissing reports whether the MDS found no RADOS object for the root as one
	// fragment.
	RootMissing bool
}

func countFragments(lab *harness.Lab, path string) int {
	lab.T.Helper()
	out := lab.Exec("ceph", "tell", "mds."+lab.FS.FilesystemName+":0", "dirfrag", "ls", path)
	lab.T.Logf("fragments of %s: %s", path, out)
	return len(harness.Decode[[]struct{}](lab.T, out))
}

func requireSplit(t *testing.T, fragments int) {
	t.Helper()
	if fragments != 2 {
		t.Fatalf("control not established: the directory has %d fragments after its split, want 2", fragments)
	}
}

func requireActive(t *testing.T, r restarted) {
	t.Helper()
	if r != (restarted{Rank: "up:active"}) {
		t.Fatalf("control not established: the MDS does not come back: %+v", r)
	}
}

// restartMDS restarts the MDS and waits until it is active or its rank is damaged.
func restartMDS(lab *harness.Lab, limit time.Duration) restarted {
	lab.T.Helper()
	daemons := lab.FS.MDSs()
	if len(daemons) != 1 {
		lab.T.Fatalf("got %d MDSs, want 1", len(daemons))
	}
	timeout := 30 * time.Second
	if err := daemons[0].Stop(lab.Ctx, &timeout); err != nil {
		lab.T.Fatal(err)
	}
	// The monitors must not take the state of the old process for the new one.
	lab.Exec("ceph", "mds", "fail", lab.FS.FilesystemName+":0")
	before := len(readLog(lab, daemons[0]))
	if err := daemons[0].Start(lab.Ctx); err != nil {
		lab.T.Fatal(err)
	}
	var r restarted
	start := time.Now()
	for time.Since(start) < limit && r.Rank != "up:active" && r.Rank != "damaged" {
		time.Sleep(2 * time.Second)
		r.Rank = rankState(lab)
	}
	// 0x1 is the inode of the root.
	r.RootMissing = strings.Contains(readLog(lab, daemons[0])[before:], "dir 0x1 object missing on disk")
	lab.T.Logf("%s after the start: %+v", time.Since(start).Round(time.Second), r)
	return r
}

// rankState returns the state of rank 0 as restarted.Rank describes it.
func rankState(lab *harness.Lab) string {
	lab.T.Helper()
	fs := harness.Decode[struct {
		Map struct {
			Damaged []int `json:"damaged"`
			Info    map[string]struct {
				Rank  int    `json:"rank"`
				State string `json:"state"`
			} `json:"info"`
		} `json:"mdsmap"`
	}](lab.T, lab.Exec("ceph", "fs", "get", lab.FS.FilesystemName, "--format", "json")).Map
	for _, mds := range fs.Info {
		if mds.Rank == 0 {
			return mds.State
		}
	}
	if slices.Contains(fs.Damaged, 0) {
		return "damaged"
	}
	return "none"
}

// readLog returns the log of the MDS from all its starts.
func readLog(lab *harness.Lab, mds *cephfs.MDS) string {
	lab.T.Helper()
	logs, err := mds.Logs(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	log, err := io.ReadAll(logs)
	if err := errors.Join(err, logs.Close()); err != nil {
		lab.T.Fatal(err)
	}
	return string(log)
}
