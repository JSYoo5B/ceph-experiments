package fscrypt

import (
	"bytes"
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

var (
	//go:embed write_files.py
	writeFilesProgram string
	//go:embed read_directory.py
	readDirectoryProgram string
)

// files is what client a writes into a directory: two files, of which the second has the
// content of the first in reverse order, a symlink and a subdirectory. Every name and the
// target of the symlink contain the word "plaintext".
type files struct {
	first, second, link, target, subdirectory string
	content                                   []byte
}

func newFiles(t *testing.T) files {
	t.Helper()
	tag := hex.EncodeToString(randomBytes(t, 6))
	return files{
		first: "plaintext-file-" + tag + ".txt", second: "plaintext-second-" + tag + ".txt", link: "plaintext-link-" + tag,
		target: "plaintext-target-" + tag + "/elsewhere", subdirectory: "plaintext-dir-" + tag,
		content: randomBytes(t, 4096+17),
	}
}

func (f files) names() []string { return []string{f.first, f.second, f.link, f.subdirectory} }

// inodes are the inode numbers of the first file and of its directory.
type inodes struct {
	File      uint64 `json:"file"`
	Directory uint64 `json:"directory"`
}

func (c *client) writeFiles(directory string, f files) inodes {
	c.lab.T.Helper()
	return harness.Decode[inodes](c.lab.T, c.python(writeFilesProgram, c.at(directory),
		f.first, hex.EncodeToString(f.content), f.second, f.link, f.target, f.subdirectory))
}

// listing is what a client sees of a directory. Lookups has the errno for each name that was
// looked up.
type listing struct {
	Entries []entry        `json:"entries"`
	Lookups map[string]int `json:"lookups"`
}

// entry is one entry of a directory. Name, Data and Target are in hexadecimal digits.
type entry struct {
	Name     string `json:"name"`
	Mode     uint32 `json:"mode"`
	Size     int64  `json:"size"`
	Ino      uint64 `json:"ino"`
	MtimeNS  int64  `json:"mtime_ns"`
	Data     string `json:"data"`
	Target   string `json:"target"`
	Children *int   `json:"children"`
	Errno    int    `json:"errno"`
}

// The file types in the mode of an entry.
const (
	typeMask    = 0o170000
	typeFile    = 0o100000
	typeSymlink = 0o120000
	typeDir     = 0o040000
)

func decodeHex(digits string) string {
	b, _ := hex.DecodeString(digits)
	return string(b)
}

func (l listing) byName(name string) (entry, bool) {
	i := slices.IndexFunc(l.Entries, func(e entry) bool { return decodeHex(e.Name) == name })
	if i < 0 {
		return entry{}, false
	}
	return l.Entries[i], true
}

// String leaves out the contents of the files.
func (l listing) String() string {
	var parts []string
	for _, e := range l.Entries {
		part := fmt.Sprintf("%q mode=%o size=%d ino=%d errno=%d data=%dB", decodeHex(e.Name), e.Mode, e.Size, e.Ino, e.Errno, len(e.Data)/2)
		if e.Target != "" {
			part += fmt.Sprintf(" target=%q", decodeHex(e.Target))
		}
		if e.Children != nil {
			part += fmt.Sprintf(" children=%d", *e.Children)
		}
		parts = append(parts, part)
	}
	return fmt.Sprintf("[%s] lookups=%v", strings.Join(parts, "; "), l.Lookups)
}

func (c *client) readDirectory(directory string, lookups ...string) listing {
	c.lab.T.Helper()
	return harness.Decode[listing](c.lab.T, c.python(readDirectoryProgram, append([]string{c.at(directory)}, lookups...)...))
}

// onlyEntry returns the name of the only entry of a directory.
func (c *client) onlyEntry(directory string) string {
	c.lab.T.Helper()
	got := c.readDirectory(directory)
	if len(got.Entries) != 1 {
		c.lab.T.Fatalf("client %s sees %s in %s, want one entry", c.name, got, directory)
	}
	return decodeHex(got.Entries[0].Name)
}

func (c *client) requireOnlyEntry(directory, want string) {
	c.lab.T.Helper()
	if got := c.onlyEntry(directory); got != want {
		c.lab.T.Fatalf("client %s sees %q in %s, want %q", c.name, got, directory, want)
	}
}

// requirePlain requires that the client sees the names, the contents and the link target that
// were written, and returns what it sees.
func (c *client) requirePlain(directory string, f files) listing {
	c.lab.T.Helper()
	got := c.readDirectory(directory)
	first, okFirst := got.byName(f.first)
	second, okSecond := got.byName(f.second)
	link, okLink := got.byName(f.link)
	_, okSubdirectory := got.byName(f.subdirectory)
	reversed := slices.Clone(f.content)
	slices.Reverse(reversed)
	if len(got.Entries) != 4 || !okFirst || !okSecond || !okLink || !okSubdirectory ||
		first.Data != hex.EncodeToString(f.content) || second.Data != hex.EncodeToString(reversed) || decodeHex(link.Target) != f.target {
		c.lab.T.Fatalf("client %s sees %s in %s, want the names, contents and link target that were written", c.name, got, directory)
	}
	return got
}

// requireLocked requires that the client sees four entries but nothing of what was written: no
// name and no link target. No file opens (ENOKEY), and no written name is found (ENOENT). It
// returns what the client sees.
func (c *client) requireLocked(directory string, f files) listing {
	c.lab.T.Helper()
	got := c.readDirectory(directory, f.names()...)
	if err := got.lockedError(f); err != nil {
		c.lab.T.Fatalf("client %s, %s: %v: %s", c.name, directory, err, got)
	}
	return got
}

func (l listing) lockedError(f files) error {
	if len(l.Entries) != 4 {
		return fmt.Errorf("want four entries")
	}
	for _, e := range l.Entries {
		name := decodeHex(e.Name)
		switch {
		case strings.Contains(name, "plaintext"):
			return fmt.Errorf("the name %q is readable", name)
		case e.Mode&typeMask == typeFile && (e.Errno != errnoENOKEY || e.Data != ""):
			return fmt.Errorf("the file %q opened with errno %d, want ENOKEY", name, e.Errno)
		case e.Mode&typeMask == typeSymlink && strings.Contains(decodeHex(e.Target), "plaintext"):
			return fmt.Errorf("the link target %q is readable", decodeHex(e.Target))
		}
	}
	for _, name := range f.names() {
		if errno, ok := l.Lookups[name]; !ok || errno != errnoENOENT {
			return fmt.Errorf("the lookup of %q has errno %d, want ENOENT", name, errno)
		}
	}
	return nil
}

// checkMetadata compares the metadata that a client sees with and without the key, by inode,
// and logs what is the same. A reference client must show the established metadata.
func (c *client) checkMetadata(keyed, locked listing) {
	c.lab.T.Helper()
	var visible []string
	for _, with := range keyed.Entries {
		i := slices.IndexFunc(locked.Entries, func(e entry) bool { return e.Ino == with.Ino })
		if i < 0 {
			c.lab.T.Fatalf("client %s does not see the inode %d of %q", c.name, with.Ino, decodeHex(with.Name))
		}
		without := locked.Entries[i]
		if err := with.metadataError(c.path, without); c.reference && err != nil {
			c.lab.T.Fatalf("client %s: %v", c.name, err)
		}
		kind := map[uint32]string{typeFile: "file", typeSymlink: "link", typeDir: "dir"}[with.Mode&typeMask]
		visible = append(visible, fmt.Sprintf("%s (same mode %t, same mtime %t, size %d for %d)",
			kind, without.Mode == with.Mode, without.MtimeNS == with.MtimeNS, without.Size, with.Size))
	}
	slices.Sort(visible)
	c.lab.T.Logf("metadata without the key: %s", strings.Join(visible, ", "))
}

// metadataError compares the metadata without the key with the established one: the mode, the
// mtime and the size of a file are the same as with the key. So is the size of the symlink
// through ceph-fuse. Through the kernel client it is 96, the size of the encoded target of 39
// bytes. The size of a directory is not compared.
func (e entry) metadataError(path string, locked entry) error {
	if locked.Mode != e.Mode || locked.MtimeNS != e.MtimeNS {
		return fmt.Errorf("the mode or the mtime of the inode %d differs without the key", e.Ino)
	}
	want := e.Size
	switch e.Mode & typeMask {
	case typeFile:
	case typeSymlink:
		if path == kernelPath {
			want = 96
		}
	default:
		return nil
	}
	if locked.Size != want {
		return fmt.Errorf("the inode %d has the size %d without the key, want %d", e.Ino, locked.Size, want)
	}
	return nil
}

// checkSnapshotName requires the established answer of a reference client: the kernel client
// shows the name of the snapshot encrypted, and ceph-fuse shows it as it is.
func (c *client) checkSnapshotName(got string) {
	c.lab.T.Helper()
	want := map[string]string{kernelPath: "encrypted", fusePath: "plaintext"}[c.path]
	if c.reference && got != want {
		c.lab.T.Fatalf("the %s client without the key sees the name of the snapshot in %s, want %s", c.path, got, want)
	}
}

// requireObjects requires that the objects of the control directory have the content and the
// names as they are, and that those of the encrypted directory have neither. The flush of the
// MDS journal writes the names to the directory objects.
func requireObjects(lab *harness.Lab, encrypted, control inodes, f files) {
	lab.T.Helper()
	status, err := lab.FS.MDSStatus(lab.Ctx)
	if err != nil || len(status.Active) != 1 {
		lab.T.Fatalf("want one active MDS: %+v, %v", status, err)
	}
	if _, err := lab.Cluster.Ceph(lab.Ctx, "tell", "mds."+status.Active[0].Name, "flush", "journal"); err != nil {
		lab.T.Fatal(err)
	}
	object := func(inode uint64) string { return fmt.Sprintf("%x.00000000", inode) }

	stored := rados(lab, "-p", lab.FS.DataPool, "get", object(control.File), "-")
	if !bytes.Equal(stored, f.content) {
		lab.T.Fatalf("control not established: the object of the unencrypted file has %d bytes that are not its content", len(stored))
	}
	stored = rados(lab, "-p", lab.FS.DataPool, "get", object(encrypted.File), "-")
	if len(stored) != 8192 || bytes.Contains(stored, f.content[:32]) || bytes.Contains(stored, f.content[len(f.content)-32:]) {
		lab.T.Fatalf("the object of the encrypted file has %d bytes, want 8192 without the first and the last 32 bytes of the content", len(stored))
	}
	names := string(rados(lab, "-p", lab.FS.MetadataPool, "listomapkeys", object(control.Directory)))
	if !strings.Contains(names, f.first+"_head") {
		lab.T.Fatalf("control not established: the object of the unencrypted directory has the names %q", names)
	}
	names = string(rados(lab, "-p", lab.FS.MetadataPool, "listomapkeys", object(encrypted.Directory)))
	if strings.Contains(names, "plaintext") || len(strings.Fields(names)) != 4 {
		lab.T.Fatalf("the object of the encrypted directory has the names %q, want four encrypted ones", names)
	}
}

// rados returns the output as it is, because the content of an object is any bytes.
func rados(lab *harness.Lab, args ...string) []byte {
	lab.T.Helper()
	result, err := lab.Cluster.RunNativeCommand(lab.Ctx, lab.Client, ceph.NativeCommand{
		Argv: append([]string{"rados"}, args...), Timeout: 2 * time.Minute, MaxStdout: 1 << 20, MaxStderr: 64 << 10, Label: "rados",
	})
	if err != nil || result.ExitCode != 0 || result.StdoutTruncated {
		lab.T.Fatalf("rados %s: exit=%d err=%v truncated=%t stderr=%.1024s", strings.Join(args, " "), result.ExitCode, err, result.StdoutTruncated, result.Stderr)
	}
	return result.Stdout
}
