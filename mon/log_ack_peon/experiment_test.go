package log_ack_peon

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestLogAckThroughPeon makes OSDs send entries for the cluster log, some to the leader of the
// monitors and some through another monitor, a peon.
func TestLogAckThroughPeon(t *testing.T) {
	// Given a stable quorum of three monitors, and three OSDs, of which at least one has its
	// session with the leader and at least one with a peon. The monitors log the messages
	// that they forward, and the OSDs their entries and sessions.
	lab := harness.Start(t)
	d := findDaemons(lab)
	layout := arrangeSessions(lab, d)
	for _, mon := range d.mons {
		adminSocket(lab, mon, "config", "set", "debug_mon", "10")
	}
	for _, osd := range d.osds {
		adminSocket(lab, osd, "config", "set", "debug_monc", "10")
	}
	w := openWindow(lab, d, layout)

	// When every OSD sends new entries and the leader commits them, while the leader, the
	// election epoch and the sessions stay as they are.
	for _, osd := range d.osds {
		adminSocket(lab, osd, "scrub_purged_snaps")
	}
	w.waitCommitted(lab)
	w.waitAcknowledged(lab)
	got := w.observe(lab)
	requireSameLayout(t, got)
	requireAcknowledgedByLeader(t, got)

	// Then every OSD gets an acknowledgement and removes its entries. The defect is
	// reproduced if an OSD keeps them, because the leader has also sent an empty reply, after
	// which the peon discards the acknowledgement.
	discarded, delivered := readPeonAcks(t, got)
	switch {
	case len(discarded) > 0:
		lab.Reproduced("a peon discards the acknowledgement of the leader, and the OSD keeps its log entries")
	case len(delivered) > 0:
		lab.NotReproduced()
	default:
		t.Fatalf("no OSD has its session with a peon: %s", got.Before)
	}
}
