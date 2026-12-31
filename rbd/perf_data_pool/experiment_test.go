package perf_data_pool

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	metadataPool = "rbd-meta"
	dataPool     = "rbd-data"
	controlPool  = "rbd-control"
)

// The images that a client writes to. striped has its metadata in metadataPool and its data
// in dataPool, and replicated has both in controlPool.
var (
	striped    = image{Pool: metadataPool, Name: "striped"}
	replicated = image{Pool: controlPool, Name: "replicated"}
)

// TestPerfDataPool asks the manager for the statistics of the images that write to an erasure
// coded data pool.
func TestPerfDataPool(t *testing.T) {
	// Given an image with its data in an erasure coded pool, and a replicated one as the
	// control.
	lab := harness.Start(t)
	lab.Exec("rbd", "pool", "init", metadataPool)
	lab.Exec("rbd", "pool", "init", controlPool)
	lab.Exec("ceph", "osd", "erasure-code-profile", "set", "probe", "k=2", "m=1", "crush-failure-domain=osd")
	lab.Exec("ceph", "osd", "pool", "create", dataPool, "4", "4", "erasure", "probe")
	lab.Exec("ceph", "osd", "pool", "set", dataPool, "allow_ec_overwrites", "true")
	lab.Exec("ceph", "osd", "pool", "application", "enable", dataPool, "rbd")
	lab.Exec("rbd", "create", striped.String(), "--data-pool", dataPool, "--size", "8M")
	lab.Exec("rbd", "create", replicated.String(), "--size", "8M")
	requireDataPool(lab, striped, dataPool)

	// When clients write to both images, and the manager reports the writes without a filter,
	// for the control pool and for the data pool. The first two reports must have the writes
	// three times in a row, and the third one must be the same each time.
	writers := startWriters(lab, striped, replicated)
	reported := waitThreeEqualReports(lab, writers)

	// Then the report for the data pool has the image. The defect is reproduced if it is
	// empty.
	if len(reported) == 0 {
		lab.Reproduced("active image absent under its data-pool filter")
		return
	}
	requireOnlyWrites(t, reported, striped)
	requireOnlyWrites(t, readIostat(lab, dataPool), striped)
	lab.NotReproduced()
}
