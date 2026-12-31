package statfs_mixed_quota

import (
	_ "embed"
	"fmt"
	"path"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	byteQuota = 64 << 20
	fileQuota = 100
	// block is the block size in which libcephfs reports the capacity.
	block = 4 << 20
	// fileBytes is the size of the file in the directory and of the one in its parent.
	fileBytes = block
)

// quotas are the quotas of a directory and of its parent. Zero is no quota.
type quotas struct {
	ParentBytes uint64 `json:"parent_bytes"`
	Bytes       uint64 `json:"bytes"`
	Files       uint64 `json:"files"`
}

// capacity is what statfs reports, in blocks.
type capacity struct {
	Blocks    uint64 `json:"f_blocks"`
	Free      uint64 `json:"f_bfree"`
	Available uint64 `json:"f_bavail"`
}

// capacity returns the capacity of the directory by the byte quota that applies to it. The
// quota of the parent also counts the file of the parent.
func (q quotas) capacity() capacity {
	quota, used := q.Bytes, uint64(fileBytes)
	if quota == 0 {
		quota, used = q.ParentBytes, 2*fileBytes
	}
	left := (quota - used) / block
	return capacity{Blocks: quota / block, Free: left, Available: left}
}

// directory is what a client reads at one directory. A quota is present if it has the
// attribute.
type directory struct {
	Inode        uint64   `json:"inode"`
	Bytes        uint64   `json:"max_bytes"`
	BytesPresent bool     `json:"max_bytes_present"`
	Files        uint64   `json:"max_files"`
	FilesPresent bool     `json:"max_files_present"`
	Used         uint64   `json:"rbytes"`
	BlockSize    uint64   `json:"f_bsize"`
	Capacity     capacity `json:"capacity"`
}

// observation is what one client reads. Unlimited is the directory above the parent, which
// has no quota.
type observation struct {
	Client      uint64    `json:"client"`
	ClientQuota string    `json:"client_quota"`
	QuotaDF     string    `json:"client_quota_df"`
	Unlimited   directory `json:"unlimited"`
	Parent      directory `json:"parent"`
	Directory   directory `json:"directory"`
}

var (
	// makeDirectoriesProgram sets quotas and writes the files with one libcephfs client.
	//
	//go:embed make_directories_with_quotas.py
	makeDirectoriesProgram string
	// readDirectoriesProgram calls statfs at each directory with another libcephfs client.
	// The defect is in this library, so the call has to go through it.
	//
	//go:embed read_quotas_and_statfs.py
	readDirectoriesProgram string
)

// root returns the directory of the case, which is named after it.
func root(lab *harness.Lab) string { return "/" + path.Base(lab.T.Name()) }

// makeDirectories makes the parent and the directory and returns the ID of the client that
// did.
func makeDirectories(lab *harness.Lab, q quotas) uint64 {
	lab.T.Helper()
	return harness.Decode[uint64](lab.T, lab.Python(makeDirectoriesProgram, lab.FS.FilesystemName, root(lab),
		fmt.Sprint(fileBytes), fmt.Sprint(q.ParentBytes), fmt.Sprint(q.Bytes), fmt.Sprint(q.Files)))
}

// observe reads the directories with a new client, once the MDS has counted both files.
func observe(lab *harness.Lab, q quotas) observation {
	lab.T.Helper()
	out := lab.Python(readDirectoriesProgram, lab.FS.FilesystemName, root(lab), fmt.Sprint(2*fileBytes))
	lab.T.Logf("%+v: %s", q, out)
	return harness.Decode[observation](lab.T, out)
}

func requireConditions(t *testing.T, o observation, q quotas, preparer uint64) {
	t.Helper()
	if err := checkConditions(o, q, preparer); err != nil {
		t.Fatalf("condition not established: %v", err)
	}
}

func requireCapacity(t *testing.T, got, want capacity) {
	t.Helper()
	if got != want {
		t.Fatalf("control not established: statfs reports %+v, want %+v", got, want)
	}
}

// checkConditions returns an error unless a client of its own with quota support has read
// the directories with these quotas, and the data pool is larger than the byte quota.
func checkConditions(o observation, q quotas, preparer uint64) error {
	if o.Client == 0 || o.Client == preparer || o.ClientQuota != "true" || o.QuotaDF != "true" {
		return fmt.Errorf("client %d after %d has client_quota=%q and client_quota_df=%q", o.Client, preparer, o.ClientQuota, o.QuotaDF)
	}
	if o.Unlimited.Inode == o.Parent.Inode || o.Parent.Inode == o.Directory.Inode || o.Unlimited.Inode == o.Directory.Inode {
		return fmt.Errorf("two directories are one: %+v", o)
	}
	for _, d := range []struct {
		name               string
		got                directory
		bytes, files, used uint64
	}{
		{"the directory without a quota", o.Unlimited, 0, 0, 2 * fileBytes},
		{"the parent", o.Parent, q.ParentBytes, 0, 2 * fileBytes},
		{"the directory", o.Directory, q.Bytes, q.Files, fileBytes},
	} {
		// A client has both attributes as soon as one of the quotas is set, the other
		// one with the value 0.
		present := d.bytes != 0 || d.files != 0
		if d.got.Bytes != d.bytes || d.got.Files != d.files || d.got.BytesPresent != present || d.got.FilesPresent != present {
			return fmt.Errorf("%s has other quotas: %+v", d.name, d.got)
		}
		if d.got.Used != d.used || d.got.BlockSize != block {
			return fmt.Errorf("%s has another size or block size: %+v", d.name, d.got)
		}
	}
	if o.Unlimited.Capacity.Blocks <= byteQuota/block {
		return fmt.Errorf("the data pool is not larger than the byte quota: %+v", o.Unlimited.Capacity)
	}
	if q.ParentBytes != 0 {
		if want := (quotas{ParentBytes: q.ParentBytes}).capacity(); o.Parent.Capacity != want {
			return fmt.Errorf("statfs at the parent reports %+v, want %+v", o.Parent.Capacity, want)
		}
	}
	return nil
}
