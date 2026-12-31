package support_blocklist_stops_schedules

import (
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestScheduleAfterBlocklist puts the RADOS clients of the manager modules on the blocklist,
// while one of the modules makes scheduled mirror snapshots.
func TestScheduleAfterBlocklist(t *testing.T) {
	// Given an image that gets a mirror snapshot every minute. This needs a peer, but nothing
	// connects to it.
	lab := harness.Start(t)
	lab.Exec("rbd", "create", image, "--size", "4M")
	lab.Exec("rbd", "mirror", "pool", "enable", "mirrored", "image")
	lab.Exec("rbd", "mirror", "pool", "peer", "add", "mirrored", "client.peer@remote")
	lab.Exec("rbd", "mirror", "image", "enable", image, "snapshot")
	lab.Exec("rbd", "mirror", "snapshot", "schedule", "add", "--pool", "mirrored", "--image", "image", "1m")
	requireTwoSnapshots(lab)

	// When the addresses of all these clients are on the blocklist. A snapshot that began
	// before can still end in the first ten seconds. The IDs of the snapshots only grow, so
	// they tell how many the schedule makes in the next five minutes.
	before := activeManager(lab)
	requireClients(t, before)
	for _, address := range before.addresses() {
		lab.Exec("ceph", "osd", "blocklist", "add", address, "3600")
	}
	time.Sleep(10 * time.Second)
	last := lastMirrorSnapshot(lab)
	time.Sleep(5 * time.Minute)
	made := lastMirrorSnapshot(lab) - last
	after := activeManager(lab)

	// Then the module connects with new clients, and the schedule goes on. The defect is
	// reproduced if there is no new snapshot until the manager starts again.
	t.Logf("the last snapshot ID grew by %d in five minutes", made)
	restartManager(lab)
	requireTwoSnapshots(lab)
	switch {
	case after.ID != before.ID:
		t.Fatal("the manager started again after the blocklist, which starts the schedules too")
	case made == 0:
		lab.Reproduced("the schedule made no mirror snapshot after the blocklist")
	case made >= 2:
		lab.NotReproduced()
	default:
		t.Fatalf("the last snapshot ID grew only by %d", made)
	}
}
