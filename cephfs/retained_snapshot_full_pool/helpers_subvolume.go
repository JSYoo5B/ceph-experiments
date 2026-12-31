package retained_snapshot_full_pool

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

const (
	enoent = "ENOENT"
	// fileBytes is the size of the file in the subvolume.
	fileBytes = 256 << 10
)

// The filesystem is not mounted in the container, so all access to it needs libcephfs.
var (
	//go:embed write_file.py
	writeFileProgram string
	//go:embed read_subvolume.py
	readSubvolumeProgram string
)

// state is what a subvolume shows at one time. The commands and reads that fail have the
// name of their error instead of the value.
type state struct {
	// Metadata is what the file ".meta" in the directory of the subvolume says.
	Metadata metadata
	// LiveDirectory tells whether the directory of the subvolume still has the live one.
	LiveDirectory bool
	// LiveFile and SnapshotFile are the SHA-256 of the file at the paths from before the
	// removal.
	LiveFile, SnapshotFile string
	// Info, GetPath and SnapshotGetPath are the answers of the volumes interface.
	Info                     info
	GetPath, SnapshotGetPath string
}

type metadata struct {
	Version string `json:"version"`
	Type    string `json:"type"`
	State   string `json:"state"`
	Path    string `json:"path"`
}

// info is the part of "ceph fs subvolume info" that the test reads.
type info struct{ State, Path, Errno string }

// withoutLiveDirectory returns the state of a subvolume that has lost its live directory
// although its metadata names it. The snapshot is still there, but no command finds it.
func (s state) withoutLiveDirectory() state {
	s.LiveDirectory, s.LiveFile = false, enoent
	s.Info = info{Errno: enoent}
	s.GetPath, s.SnapshotGetPath = enoent, enoent
	return s
}

// content returns the content of the file with this label.
func content(label string) []byte {
	return bytes.Repeat([]byte(label), fileBytes/len(label)+1)[:fileBytes]
}

func digest(label string) string {
	sum := sha256.Sum256(content(label))
	return hex.EncodeToString(sum[:])
}

// writeFile replaces the content of a file.
func writeFile(lab *harness.Lab, path, label string) {
	lab.T.Helper()
	if written := lab.Python(writeFileProgram, lab.FS.FilesystemName, path, label, fmt.Sprint(fileBytes)); written != digest(label) {
		lab.T.Fatalf("condition not established: %s has the SHA-256 %s, want %s", path, written, digest(label))
	}
}

// readSubvolume reads the state of the subvolume with a new client. The paths are those from
// before the removal.
func readSubvolume(lab *harness.Lab, live, saved string) state {
	lab.T.Helper()
	files := harness.Decode[struct {
		Metadata      metadata `json:"metadata"`
		LiveDirectory bool     `json:"live_directory"`
		LiveFile      string   `json:"live_file"`
		SnapshotFile  string   `json:"snapshot_file"`
	}](lab.T, lab.Python(readSubvolumeProgram, lab.FS.FilesystemName, live, saved))
	fs := lab.FS.FilesystemName
	s := state{
		Metadata: files.Metadata, LiveDirectory: files.LiveDirectory, LiveFile: files.LiveFile, SnapshotFile: files.SnapshotFile,
		GetPath:         runCeph(lab, "fs", "subvolume", "getpath", fs, subvolume).outOrErrno(),
		SnapshotGetPath: runCeph(lab, "fs", "subvolume", "snapshot", "getpath", fs, subvolume, snapshot).outOrErrno(),
	}
	if c := runCeph(lab, "fs", "subvolume", "info", fs, subvolume); c.ok() {
		s.Info = harness.Decode[info](lab.T, c.Out)
	} else {
		s.Info.Errno = c.outOrErrno()
	}
	lab.T.Logf("%+v", s)
	return s
}

func requireComplete(t *testing.T, s state, live, saved string) {
	t.Helper()
	want := state{
		Metadata: metadata{Version: "2", Type: "subvolume", State: "complete", Path: live}, LiveDirectory: true,
		LiveFile: digest("live content"), SnapshotFile: digest("snapshot content"),
		Info: info{State: "complete", Path: live}, GetPath: live, SnapshotGetPath: saved,
	}
	if s != want {
		t.Fatalf("condition not established: the subvolume is %+v, want %+v", s, want)
	}
}

// requireRetained requires that only the snapshot of the subvolume is left.
func requireRetained(t *testing.T, s, before state) {
	t.Helper()
	want := before
	want.Metadata.State, want.Metadata.Path = "snapshot-retained", ""
	want.GetPath, want.Info.State = enoent, "snapshot-retained"
	// The volumes module deletes the live directory later, and info may leave out its path.
	want.LiveDirectory, want.LiveFile, want.Info.Path = s.LiveDirectory, s.LiveFile, s.Info.Path
	if s != want {
		t.Fatalf("the second removal did not retain the snapshot: %+v, want %+v", s, want)
	}
}

// removeSnapshot removes the snapshot and requires that the subvolume goes with it.
func removeSnapshot(lab *harness.Lab) {
	lab.T.Helper()
	fs := lab.FS.FilesystemName
	lab.Exec("ceph", "fs", "subvolume", "snapshot", "rm", fs, subvolume, snapshot)
	type entry struct {
		Name string `json:"name"`
	}
	left := harness.Decode[[]entry](lab.T, lab.Exec("ceph", "fs", "subvolume", "ls", fs, "--format", "json"))
	if slices.Contains(left, entry{subvolume}) {
		lab.T.Fatalf("the subvolume is still listed after the removal of its snapshot: %v", left)
	}
}

// command is the result of a ceph command. Errno is the name of the error that it reported,
// if any.
type command struct {
	Exit               int
	Out, Stderr, Errno string
}

func (c command) ok() bool { return c.Exit == 0 }

// outOrErrno returns the output of a command that succeeded. For another one it returns the
// name of the error, or all it said if it did not name one.
func (c command) outOrErrno() string {
	switch {
	case c.ok():
		return c.Out
	case c.Errno != "":
		return c.Errno
	}
	return fmt.Sprintf("exit code %d: %s", c.Exit, c.Stderr)
}

// runCeph runs a ceph command. Its error is a result and does not fail the test.
func runCeph(lab *harness.Lab, args ...string) command {
	lab.T.Helper()
	result, err := lab.Cluster.RunNativeCommand(lab.Ctx, lab.Client, ceph.NativeCommand{
		Argv:    append([]string{"ceph", "--connect-timeout", "5"}, args...),
		Timeout: 3 * time.Minute, MaxStdout: 16 << 10, MaxStderr: 16 << 10, Label: "ceph " + strings.Join(args[:3], " "),
	})
	if err != nil || !result.Complete() {
		lab.T.Fatalf("ceph %s has no complete result: %v", strings.Join(args, " "), err)
	}
	c := command{Exit: result.ExitCode, Out: strings.TrimSpace(string(result.Stdout)), Stderr: string(result.Stderr)}
	if !c.ok() {
		c.Errno = reportedErrno(c.Stderr)
		lab.T.Logf("ceph %s: exit code %d: %s", strings.Join(args, " "), c.Exit, c.Stderr)
	}
	return c
}

// reportedErrno returns the name in the last line of ceph that begins with "Error" and a
// name, such as "Error ENOENT: no such file".
func reportedErrno(stderr string) string {
	errno := ""
	for line := range strings.Lines(stderr) {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "Error E"); ok {
			if name, _, ok := strings.Cut(rest, ":"); ok && !strings.Contains(name, " ") {
				errno = "E" + name
			}
		}
	}
	return errno
}

func requireNoSpaceForMetadata(t *testing.T, removal command) {
	t.Helper()
	if removal.ok() || !failedToWriteMetadata(removal.Stderr) {
		t.Fatalf("condition not established: the removal on the full cluster did not fail to write its metadata: %+v", removal)
	}
}

// failedToWriteMetadata reports whether a removal failed because there was no space for its
// metadata. Corrected versions report ENOSPC with the operation. Affected ones report EINVAL
// with the traceback of a cephfs.NoSpace that the flush of the metadata raised.
func failedToWriteMetadata(stderr string) bool {
	isWrite := func(operation string) bool { return operation == "fsync failed" || operation == "error in write" }
	var wrapped, inFlush bool
	for line := range strings.SplitSeq(stderr, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "Error "):
			if reason, ok := strings.CutPrefix(line, "Error ENOSPC:"); ok && isWrite(strings.TrimSpace(reason)) {
				return true
			}
			wrapped, inFlush = strings.HasPrefix(line, "Error EINVAL: Traceback"), false
		case strings.HasPrefix(line, "Traceback ("):
			// The frame and the exception must belong to the same traceback. The command can
			// print a chained outer exception too.
			inFlush = false
		case wrapped && strings.HasPrefix(line, `File "`) && strings.HasSuffix(line, ", in flush"):
			file, _, ok := strings.Cut(strings.TrimPrefix(line, `File "`), `", line `)
			inFlush = inFlush || ok && (file == "metadata_manager.py" || strings.HasSuffix(file, "/metadata_manager.py"))
		case wrapped && inFlush && strings.HasPrefix(line, "cephfs.NoSpace: "):
			operation, _, _ := strings.Cut(strings.TrimPrefix(line, "cephfs.NoSpace: "), ":")
			if isWrite(operation) {
				return true
			}
		}
	}
	return false
}
