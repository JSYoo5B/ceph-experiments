package client_evict_without_filter_evicts_all

import (
	_ "embed"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// writeAroundEvictionProgram has the three libcephfs clients in one process.
//
//go:embed write_around_eviction.py
var writeAroundEvictionProgram string

// client is what a client showed at one time.
type client struct {
	// Session reports whether the MDS has a session of the client.
	Session bool `json:"session"`
	// Blocked reports whether its address is on the blocklist of the OSDs.
	Blocked bool `json:"blocked"`
	// Writes reports whether it could make a file with data.
	Writes bool `json:"writes"`
}

var (
	serving = client{Session: true, Writes: true}
	evicted = client{Blocked: true}
)

// eviction is the result of the command and the clients before and after it.
type eviction struct {
	Before []client `json:"before"`
	Exit   int      `json:"exit"`
	Output string   `json:"output"`
	After  []client `json:"after"`
}

// refusedWithoutFilter reports whether the command was refused because it has no filter: 22
// is the exit code of ceph for EINVAL.
func (e eviction) refusedWithoutFilter() bool {
	return e.Exit == 22 && strings.Contains(e.Output, "saw 0 of filters")
}

func writeAroundEviction(lab *harness.Lab, filterByID bool) eviction {
	lab.T.Helper()
	got := harness.Decode[eviction](lab.T, lab.Python(writeAroundEvictionProgram, lab.FS.FilesystemName, strconv.FormatBool(filterByID)))
	lab.T.Logf("%+v", got)
	return got
}

func requireSuccess(t *testing.T, e eviction) {
	t.Helper()
	if e.Exit != 0 {
		t.Fatalf("control not established: the eviction by ID exited with %d: %s", e.Exit, e.Output)
	}
}

func requireClients(t *testing.T, got []client, want ...client) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("control not established: the clients are %+v, want %+v", got, want)
	}
}
