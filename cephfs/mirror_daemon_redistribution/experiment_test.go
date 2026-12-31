package mirror_daemon_redistribution

import (
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

var directories = []string{"/daemon-a", "/daemon-b", "/daemon-c", "/daemon-d"}

func TestReplacedDaemonOnBridgeNetwork(t *testing.T) { testReplacedDaemon(t, "bridge") }
func TestReplacedDaemonOnHostNetwork(t *testing.T)   { testReplacedDaemon(t, "host") }

// testReplacedDaemon replaces one of the two daemons that mirror four directories.
func testReplacedDaemon(t *testing.T, network string) {
	// Given two daemons that both deliver snapshots of their directories.
	lab := harness.Start(t, harness.OnNetwork(network))
	m := newMirror(lab)
	initial := m.takeSnapshots("initial")
	m.start("a", "b")
	pair := m.waitMembers("a", "b")
	owners := m.waitOwners(pair, "a", "b")
	m.requireDelivered(initial, owners)
	m.requireReportsOwnDirectories("a", pair, owners)

	// Daemon b takes over all directories when a stops, and is alone after the removal of a.
	m.stopDaemon("a")
	owners = m.waitOwners(pair, "b")
	m.requireDelivered(m.takeSnapshots("a-stopped"), owners)
	m.removeDaemon("a")
	alone := m.waitMembers("b")

	// When a new daemon joins under the name of the removed one, and the MGR has a minute
	// more than the five minutes for which it does not move a directory again.
	m.addDaemon("a")
	joined := m.waitMembers("a", "b")
	requireReplaced(t, pair, alone, joined)
	held := m.watchDistribution(joined, 6*time.Minute)

	// Then both daemons have directories and deliver new snapshots. The defect is reproduced
	// if the new daemon has none.
	switch {
	case held["b"] == len(directories) && held["a"] == 0:
		m.logManagerErrors()
		lab.Reproduced("the MGR kept all directories on the survivor after the replacement joined")
	case held["a"] > 0 && held["b"] > 0 && held["a"]+held["b"] == len(directories):
		owners = m.waitOwners(joined, "a", "b")
		m.requireDelivered(m.takeSnapshots("replacement"), owners)
		lab.NotReproduced()
	default:
		t.Fatalf("the daemons hold %v of the %d directories", held, len(directories))
	}
}
