package ec_sparse_read_past_end

import (
	_ "embed"
	"strconv"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

const pool = "rbd"

// The rbd command cannot write or read a part of an image, so both use librbd.
var (
	//go:embed write_image_start.py
	writeProgram string
	//go:embed read_image_sparse.py
	readProgram string
)

// content is what a read returned: the numbers of bytes with data and of zeros, or the name
// of the error.
type content struct {
	Error       string
	Data, Zeros int
	// Reply is the number of bytes in the reply of the OSD.
	Reply int
}

// createErasureCodedPool creates a pool for the data of images with two data shards and one
// coding shard.
func createErasureCodedPool(lab *harness.Lab, name string) {
	lab.T.Helper()
	if _, err := lab.Cluster.CreatePool(lab.Ctx, ceph.PoolConfig{
		Name: name, Application: "rbd", PGNum: 8, MinSize: 2,
		ErasureCode: &ceph.ErasureCodeConfig{K: 2, M: 1, AllowOverwrites: true},
	}); err != nil {
		lab.T.Fatal(err)
	}
	lab.WaitClean(lab.Site)
}

// createImage creates an image of 16 MiB with objects of 4 MiB. It has its data in dataPool
// if there is one.
func createImage(lab *harness.Lab, name, dataPool string) {
	lab.T.Helper()
	args := []string{"rbd", "create", pool + "/" + name, "--size", "16M", "--object-size", "4M"}
	if dataPool != "" {
		args = append(args, "--data-pool", dataPool)
	}
	lab.Exec(args...)
	info := harness.Decode[struct {
		DataPool string `json:"data_pool"`
	}](lab.T, lab.Exec("rbd", "info", "--format", "json", pool+"/"+name))
	if info.DataPool != dataPool {
		lab.T.Fatalf("condition not established: %s has the data pool %q", name, info.DataPool)
	}
}

// writeStart writes this number of bytes without a zero to the start of the image.
func writeStart(lab *harness.Lab, name string, size int) {
	lab.T.Helper()
	lab.Python(writeProgram, pool, name, strconv.Itoa(size))
}

// readSparse reads with a new client, which has nothing of the image in its cache.
func readSparse(lab *harness.Lab, name string, offset, length int) content {
	lab.T.Helper()
	got := harness.Decode[content](lab.T, lab.Python(readProgram, pool, name, strconv.Itoa(offset), strconv.Itoa(length)))
	lab.T.Logf("%s, %d bytes at %d: %+v", name, length, offset, got)
	return got
}

func requireContent(t *testing.T, got, want content) {
	t.Helper()
	if got != want {
		t.Fatalf("control not established: the read returned %+v, want %+v", got, want)
	}
}
