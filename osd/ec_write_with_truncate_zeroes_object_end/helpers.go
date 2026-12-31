package ec_write_with_truncate_zeroes_object_end

import (
	_ "embed"
	"strconv"
	"strings"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

const (
	erasureCoded = "erasure"
	// replicated is a pool of setup.yaml.
	replicated = "replicated"
)

// The rados command cannot send two changes in one operation, so this uses librados.
//
//go:embed write_and_truncate.py
var writeAndTruncateProgram string

// run is a part of an object with equal bytes: the byte and the length.
type run [2]int

var (
	// intact is the object after the write and the truncate.
	intact = []run{{'a', 8192}, {'b', 4096}, {'a', 3712}}
	// zeroed is the object with zeros from the end of the write on.
	zeroed = []run{{'a', 8192}, {'b', 4096}, {0, 3712}}
)

// createErasureCodedPool creates the pool with stripes of 8 KiB, 4 KiB for each data shard.
// It does not have the optimizations of Tentacle, which use other code.
func createErasureCodedPool(lab *harness.Lab) {
	lab.T.Helper()
	if _, err := lab.Cluster.CreatePool(lab.Ctx, ceph.PoolConfig{
		Name: erasureCoded, Application: "rados", PGNum: 8, MinSize: 2,
		ErasureCode: &ceph.ErasureCodeConfig{K: 2, M: 1, AllowOverwrites: true},
	}); err != nil {
		lab.T.Fatal(err)
	}
	lab.WaitClean(lab.Site)
	for _, pool := range harness.Decode[[]struct {
		Name        string `json:"pool_name"`
		Flags       string `json:"flags_names"`
		StripeWidth int    `json:"stripe_width"`
	}](lab.T, lab.Exec("ceph", "osd", "pool", "ls", "detail", "--format", "json")) {
		if pool.Name != erasureCoded {
			continue
		}
		lab.T.Logf("%+v", pool)
		if pool.StripeWidth != 8192 || strings.Contains(pool.Flags, "optimizations") {
			lab.T.Fatalf("condition not established: the pool is %+v", pool)
		}
		return
	}
	lab.T.Fatalf("found no pool %s", erasureCoded)
}

// writeAndTruncate changes a new object in this number of operations and returns its content.
func writeAndTruncate(lab *harness.Lab, pool string, operations int) []run {
	lab.T.Helper()
	name := "operations-" + strconv.Itoa(operations)
	got := harness.Decode[[]run](lab.T, lab.Python(writeAndTruncateProgram, pool, name, strconv.Itoa(operations)))
	lab.T.Logf("pool %s, %d operations: %v", pool, operations, got)
	return got
}
