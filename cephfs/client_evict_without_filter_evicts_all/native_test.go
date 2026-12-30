package client_evict_without_filter_evicts_all_test

import (
	_ "embed"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// evictProgram mounts the clients and sends the commands.
//
//go:embed evict.py
var evictProgram string

// TestEvictWithoutFilter reports whether the eviction command of the MDS without
// a filter evicts every client.
func TestEvictWithoutFilter(t *testing.T) {
	// Given three clients that write. An eviction with the ID of the third one
	// leaves the other two alone.
	lab := harness.Start(t)

	// When the command is sent without a filter.
	r := harness.Decode[report](t, lab.Python(evictProgram, lab.FS.FilesystemName))
	t.Logf("before: %+v", r.Start)
	t.Logf("client evict with an ID: %+v", r.ByID)
	t.Logf("client evict: %+v", r.NoFilter)

	// Then an affected MDS evicts and blocklists the two clients, and a fixed one
	// refuses the command and they keep writing.
	lab.Report(judge(r))
}
