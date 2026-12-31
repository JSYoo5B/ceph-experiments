package mirror_blockdiff_empty_versions

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// directory is the mirrored directory.
const directory = "/probe"

// The filesystems are not mounted in the containers, so all access to them needs libcephfs.
var (
	//go:embed write_file.py
	writeFileProgram string
	//go:embed truncate_and_extend.py
	truncateAndExtendProgram string
	//go:embed create_snapshot.py
	createSnapshotProgram string
	//go:embed read_snapshot.py
	readSnapshotProgram string
)

// site is one cluster with its filesystem.
type site struct {
	harness.Site
	lab *harness.Lab
}

func siteOf(lab *harness.Lab, name string) site {
	lab.T.Helper()
	return site{Site: lab.On(name), lab: lab}
}

func (s site) python(program string, args ...string) string {
	s.lab.T.Helper()
	return s.lab.ExecIn(s.Client, append([]string{"python3", "-c", program, s.FS.FilesystemName}, args...)...)
}

func (s site) writeFile(path, letter string, size int) {
	s.lab.T.Helper()
	s.python(writeFileProgram, path, letter, fmt.Sprint(size))
}

func (s site) truncateAndExtend(path string, size int) {
	s.lab.T.Helper()
	s.python(truncateAndExtendProgram, path, fmt.Sprint(size))
}

// file is one file in a snapshot. The inode number belongs to its filesystem.
type file struct {
	Inode  uint64 `json:"inode"`
	Size   uint64 `json:"size"`
	SHA256 string `json:"sha256"`
}

// snapshot is a snapshot of the mirrored directory in one filesystem, which gives it the
// ID. Without the snapshot the ID is 0.
type snapshot struct {
	Name  string          `json:"-"`
	ID    uint64          `json:"id"`
	Files map[string]file `json:"files"`
}

// takeSnapshot takes a snapshot of the mirrored directory and reads it.
func (s site) takeSnapshot(name string) snapshot {
	s.lab.T.Helper()
	s.python(createSnapshotProgram, directory, name)
	got := s.readSnapshot(name)
	if got.ID == 0 || got.Files["f"].Inode == 0 || got.Files["g"].Inode == 0 {
		s.lab.T.Fatalf("condition not established: the source has the snapshot %+v", got)
	}
	return got
}

func (s site) readSnapshot(name string) snapshot {
	s.lab.T.Helper()
	got := harness.Decode[snapshot](s.lab.T, s.python(readSnapshotProgram, directory, name, "f", "g"))
	got.Name = name
	s.lab.T.Logf("snapshot %+v", got)
	return got
}

// has reports whether the filesystem has the snapshot of the other one, with the same sizes
// and contents of the files.
func (s site) has(want snapshot) bool {
	s.lab.T.Helper()
	got := s.readSnapshot(want.Name)
	return got.ID != 0 && maps.EqualFunc(got.Files, want.Files, func(a, b file) bool {
		return a.Size == b.Size && a.SHA256 == b.SHA256
	})
}

func requireOnlyChangeOfF(t *testing.T, before, after snapshot) {
	t.Helper()
	if after.Files["g"] != before.Files["g"] || after.Files["f"].Inode != before.Files["f"].Inode {
		t.Fatalf("condition not established: more than the content of f has changed: %+v, then %+v", before, after)
	}
}

// content tells whether a version of an object has data.
type content bool

const (
	hasData content = true
	isEmpty content = false
)

// firstObject returns the sizes of the first object of a file in the snapshot previous and
// now.
func (s site) firstObject(f file, previous snapshot) (then, now uint64, err error) {
	s.lab.T.Helper()
	object := fmt.Sprintf("%x.00000000", f.Inode)
	return versionSizes([]byte(s.lab.ExecIn(s.Client, "rados", "-p", s.FS.DataPool, "listsnaps", object, "--format", "json")), previous.ID)
}

func (s site) requireFirstObject(f file, previous snapshot, wantThen, wantNow content) {
	s.lab.T.Helper()
	then, now, err := s.firstObject(f, previous)
	if err != nil || content(then > 0) != wantThen || content(now > 0) != wantNow {
		s.lab.T.Fatalf("condition not established: the first object of the inode %d has %d bytes in %s (want data: %t) and %d now (want data: %t): %v",
			f.Inode, then, previous.Name, wantThen, now, wantNow, err)
	}
}

// waitFirstObjectEmpty waits until the first object of a file is empty in the snapshot
// previous and now. The MDS truncates the object after it has answered the client.
func (s site) waitFirstObjectEmpty(f file, previous snapshot) {
	s.lab.T.Helper()
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(time.Second) {
		then, now, err := s.firstObject(f, previous)
		if err == nil && then == 0 && now == 0 {
			return
		}
		if time.Now().After(deadline) {
			s.lab.T.Fatalf("condition not established: the first object of f has %d bytes in %s and %d now, want none in both: %v", then, previous.Name, now, err)
		}
	}
}

// versionSizes reads the JSON of "rados listsnaps" for one object and
// returns the size of the clone that holds the snapshot previous and the
// size of the head. Every version must have an ID, the text "head" or a
// number, and a size, and every snapshot of a clone an ID; a size of 0 is
// an observation, a missing or null one is not. It refuses a listing in
// which previous, which must not be 0, is in no clone or in two, the object
// has no head, or a clone holds a snapshot newer than previous: the head is
// then not the version that follows the clone of previous.
func versionSizes(listing []byte, previous uint64) (clone, head uint64, err error) {
	var object struct {
		Clones *[]struct {
			ID        json.RawMessage `json:"id"`
			Snapshots *[]struct {
				ID *uint64 `json:"id"`
			} `json:"snapshots"`
			Size *uint64 `json:"size"`
		} `json:"clones"`
	}
	fail := func(format string, args ...any) (uint64, uint64, error) {
		return 0, 0, fmt.Errorf("object versions %s: %s", listing, fmt.Sprintf(format, args...))
	}
	if previous == 0 {
		return fail("no previous snapshot ID to look for")
	}
	if err := json.Unmarshal(listing, &object); err != nil {
		return fail("%v", err)
	}
	if object.Clones == nil {
		return fail("no list of versions")
	}
	var hasClone, hasHead bool
	for _, version := range *object.Clones {
		if version.Size == nil {
			return fail("a version has no size")
		}
		if string(version.ID) == `"head"` {
			if hasHead {
				return fail("two heads")
			}
			hasHead, head = true, *version.Size
			continue
		}
		var id uint64
		if len(version.ID) == 0 || string(version.ID) == "null" || json.Unmarshal(version.ID, &id) != nil {
			return fail("a version has the ID %q, neither \"head\" nor a number", version.ID)
		}
		if version.Snapshots == nil {
			return fail("clone %d has no list of snapshots", id)
		}
		for _, snapshot := range *version.Snapshots {
			switch {
			case snapshot.ID == nil:
				return fail("a snapshot of clone %d has no ID", id)
			case *snapshot.ID > previous:
				return fail("a clone holds snapshot %d, newer than %d", *snapshot.ID, previous)
			case *snapshot.ID == previous && hasClone:
				return fail("two clones hold snapshot %d", previous)
			case *snapshot.ID == previous:
				hasClone, clone = true, *version.Size
			}
		}
	}
	if !hasClone || !hasHead {
		return fail("clone of snapshot %d found: %t, head found: %t", previous, hasClone, hasHead)
	}
	return clone, head, nil
}
