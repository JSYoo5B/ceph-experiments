package dashboard_evict_one_client_evicts_all

import (
	"fmt"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type evictionCase struct {
	throughDashboard bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestEvictOneClient evicts one of two clients that write.
func TestEvictOneClient(t *testing.T) {
	// The cases share the cluster: each starts two clients of its own and looks only at
	// these, and an eviction does not concern clients that start later.
	lab := harness.Start(t)
	startDashboard(lab)
	for name, c := range map[string]evictionCase{
		"with the CLI": {
			throughDashboard:     false,
			reproducesOnAffected: false,
		},
		"through the Dashboard": {
			throughDashboard:     true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testEviction(lab.In(t), c) })
	}
}

func testEviction(lab *harness.Lab, c evictionCase) {
	// Given a filesystem with two clients that write.
	chosen, other := startTwoClients(lab)

	// When one of them is evicted. The CLI sends its ID to the MDS as a filter. The
	// Dashboard gets a DELETE request for this ID.
	if c.throughDashboard {
		listed := evictThroughDashboard(lab, chosen)
		requireListed(lab.T, listed, chosen, other)
	} else {
		lab.Exec("ceph", "tell", "mds."+lab.FS.FilesystemName+":0", "client", "evict", fmt.Sprintf("id=%d", chosen))
	}

	// Then only this client has lost its session and cannot write. The defect is
	// reproduced if the other one has too.
	got := observeFates(lab, chosen, other)
	if !c.reproducesOnAffected {
		requireOnlyChosenEvicted(lab.T, got)
		return
	}
	switch got {
	case bothEvicted:
		lab.Reproduced("the eviction of one client evicts the other one too")
	case onlyChosenEvicted:
		lab.NotReproduced()
	default:
		lab.T.Fatalf("neither one nor both clients were evicted: %+v", got)
	}
}
