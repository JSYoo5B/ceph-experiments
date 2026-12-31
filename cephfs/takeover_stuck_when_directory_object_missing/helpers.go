package takeover_stuck_when_directory_object_missing

import (
	"context"
	_ "embed"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

//go:embed open_files_and_exit.py
var openFilesProgram string

// inode is the number of a directory.
type inode uint64

// object is the name of the directory in the metadata pool.
func (i inode) object() string { return fmt.Sprintf("%x.00000000", uint64(i)) }

// openFiles leaves open files of a lost client in a new directory.
func openFiles(lab *harness.Lab, path string, count int) inode {
	lab.T.Helper()
	out := lab.Python(openFilesProgram, lab.FS.FilesystemName, path, strconv.Itoa(count))
	number, err := strconv.ParseUint(out, 16, 64)
	if err != nil {
		lab.T.Fatalf("the inode of %s: %v", path, err)
	}
	return inode(number)
}

// flushJournal writes the metadata from the journal to its objects. It requires that the
// directory has its object then, and that the list of open files, which the next MDS reads,
// has at least the files of the test.
func flushJournal(lab *harness.Lab, directory inode, files int) {
	lab.T.Helper()
	pool := lab.FS.MetadataPool
	lab.Exec("ceph", "tell", "mds."+lab.FS.FilesystemName+":0", "flush", "journal")
	lab.Exec("rados", "--pool", pool, "stat", directory.object())
	_, err := harness.Poll(lab.Ctx, time.Minute, 30*time.Second, time.Second, func(context.Context) (int, bool, error) {
		open := len(strings.Split(lab.Exec("rados", "--pool", pool, "listomapkeys", "mds0_openfiles.0"), "\n"))
		return open, open >= files, nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the list of open files: %v", err)
	}
}

// failFilesystem ends the MDS of the filesystem, and no other one takes over until
// startFilesystem.
func failFilesystem(lab *harness.Lab) {
	lab.T.Helper()
	lab.Exec("ceph", "fs", "fail", lab.FS.FilesystemName)
}

func startFilesystem(lab *harness.Lab) {
	lab.T.Helper()
	lab.Exec("ceph", "fs", "set", lab.FS.FilesystemName, "joinable", "true")
}

// rank is what rank 0 showed.
type rank struct {
	State string
	// Damaged tells whether the MDS lists the directory as damaged.
	Damaged bool
}

// waitRank waits until rank 0 is active, or until it has been in the same state for two
// minutes. The longest regular one is up:reconnect, in which the MDS gives the lost client 45
// seconds.
func waitRank(lab *harness.Lab, directory inode) rank {
	lab.T.Helper()
	var last string
	since := time.Now()
	for time.Since(since) < 2*time.Minute {
		state := readState(lab)
		if state != last {
			lab.T.Logf("rank 0: %q after %q for %s", state, last, time.Since(since).Round(time.Second))
			last, since = state, time.Now()
		}
		if state == "up:active" {
			return rank{State: state, Damaged: listsDamage(lab, directory)}
		}
		time.Sleep(time.Second)
	}
	return rank{State: last}
}

// readState returns the state of rank 0, or nothing while it has no MDS.
func readState(lab *harness.Lab) string {
	lab.T.Helper()
	daemons := harness.Decode[struct {
		Map struct {
			Info map[string]struct {
				Rank  int    `json:"rank"`
				State string `json:"state"`
			} `json:"info"`
		} `json:"mdsmap"`
	}](lab.T, lab.Exec("ceph", "fs", "get", lab.FS.FilesystemName, "--format", "json")).Map.Info
	for _, daemon := range daemons {
		if daemon.Rank == 0 {
			return daemon.State
		}
	}
	return ""
}

// listsDamage tells whether the MDS lists the directory as damaged. It is false only for an
// empty list, and any other damage fails the test.
func listsDamage(lab *harness.Lab, directory inode) bool {
	lab.T.Helper()
	type entry struct {
		Type  string `json:"damage_type"`
		Inode inode  `json:"ino"`
		Path  string `json:"path"`
	}
	entries := harness.Decode[[]entry](lab.T, lab.Exec("ceph", "tell", fmt.Sprintf("mds.%s:0", lab.FS.FilesystemName), "damage", "ls"))
	lab.T.Logf("damage: %+v", entries)
	if len(entries) == 0 {
		return false
	}
	if len(entries) != 1 || entries[0].Type != "dir_frag" || entries[0].Inode != directory {
		lab.T.Fatalf("the MDS lists other damage than that of the directory %d: %+v", directory, entries)
	}
	return true
}
