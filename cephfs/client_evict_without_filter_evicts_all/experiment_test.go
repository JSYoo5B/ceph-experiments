package client_evict_without_filter_evicts_all

import (
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type evictCase struct {
	// filterByID adds the filter "id=" with the ID of the third client to the command.
	filterByID bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestEvict sends "client evict" to an MDS that serves three clients.
func TestEvict(t *testing.T) {
	for name, c := range map[string]evictCase{
		"with the ID of the third client": {
			filterByID:           true,
			reproducesOnAffected: false,
		},
		"without a filter": {
			filterByID:           false,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testEvict(t, c) })
	}
}

func testEvict(t *testing.T, c evictCase) {
	// Given a filesystem with one MDS.
	lab := harness.Start(t)

	// When the MDS gets the command while three clients use the filesystem. One Python
	// program does all of this, because the clients end with their process:
	//  1. Three clients mount the filesystem, and each writes a file.
	//  2. "ceph tell mds.<filesystem>:0 client evict" is sent, with "id=<ID of the third
	//     client>" if filterByID is set.
	//  3. Each client tries to write another file.
	got := writeAroundEviction(lab, c.filterByID)
	requireClients(t, got.Before, serving, serving, serving)

	// Then a command with an ID evicts this client, and one without a filter is refused.
	// The defect is reproduced if the latter evicts every client.
	if !c.reproducesOnAffected {
		requireSuccess(t, got)
		requireClients(t, got.After, serving, serving, evicted)
		return
	}
	switch {
	case got.Exit == 0 && slices.Equal(got.After, []client{evicted, evicted, evicted}):
		lab.Reproduced("the command without a filter evicted and blocklisted every client")
	case got.refusedWithoutFilter() && slices.Equal(got.After, []client{serving, serving, serving}):
		lab.NotReproduced()
	default:
		t.Fatalf("the command neither evicted every client nor was refused for the missing filter: %+v", got)
	}
}
