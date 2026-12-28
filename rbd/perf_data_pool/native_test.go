package perf_data_pool_test

import (
	_ "embed"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// sampleStats creates the erasure-coded pool and the images, writes to the
// images and prints three consecutive samples of their statistics.
//
//go:embed sample_stats.py
var sampleStats string

// TestRBDPerfDataPool reports whether the RBD image statistics filtered by an
// erasure-coded data pool leave out an image that writes to it.
func TestRBDPerfDataPool(t *testing.T) {
	// Given an image with its metadata in the replicated pool rbd-meta and its
	// data in the 2+1 erasure-coded pool rbd-data, and as the control an image
	// in the replicated pool rbd-control.
	lab := harness.Start(t)

	// When both images are written to and the statistics are read without a
	// filter, for rbd-control and for rbd-data.
	out := lab.Python(sampleStats)
	t.Log(out)
	stats := harness.Decode[observation](t, out)

	// Then an affected manager reports nothing for rbd-data, although the
	// other two reports have the writes, and a fixed one reports the image.
	lab.Report(judge(stats))
}
