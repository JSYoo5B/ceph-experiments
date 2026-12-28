package log_ack_peon_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

// TestMONLogAckThroughPeon reports whether an OSD whose MON session is with a
// peon gets the leader's acknowledgement of its cluster log entries.
func TestMONLogAckThroughPeon(t *testing.T) {
	// Given a stable quorum of three MONs and three OSDs, of which one has its
	// session with the leader and one with a peon.
	lab := harness.Start(t)
	c := newLogAckCase(t, lab)
	layout := c.arrangeSessions(t)

	// When every OSD sends new cluster log entries and the leader commits
	// them, while leader, election epoch and sessions stay as they are.
	w := c.openWindow(t, layout)
	c.scrubPurgedSnaps(t)
	w.waitCommitted(t)

	// Then an affected leader also answers the forwarded entries with an empty
	// route, so that the peon discards the acknowledgement and the OSD keeps
	// its entries. Otherwise every OSD trims its queue.
	w.waitAcknowledged(t)
	lab.Report(judgeLogAcks(w.observe(t)))
}

// logAckDaemon is a MON or an OSD by the name of its entity.
type logAckDaemon struct {
	name string
	ctr  interface {
		AdminSocket(context.Context, ...string) ([]byte, error)
		Logs(context.Context) (io.ReadCloser, error)
	}
}

// logAckCase is the cluster with its MONs and OSDs.
type logAckCase struct {
	lab        *harness.Lab
	monitors   []*ceph.MonitorContainer
	mons, osds []logAckDaemon
}

func newLogAckCase(t *testing.T, lab *harness.Lab) *logAckCase {
	t.Helper()
	c := &logAckCase{lab: lab}
	var err error
	if c.monitors, err = lab.Cluster.Monitors(lab.Ctx); err != nil || len(c.monitors) != 3 {
		t.Fatalf("got %d monitors: %v", len(c.monitors), err)
	}
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil || len(osds) != 3 {
		t.Fatalf("got %d OSDs: %v", len(osds), err)
	}
	for _, m := range c.monitors {
		c.mons = append(c.mons, logAckDaemon{"mon." + m.DaemonName, m})
	}
	for _, o := range osds {
		c.osds = append(c.osds, logAckDaemon{fmt.Sprintf("osd.%d", o.ID), o})
	}
	return c
}

// arrangeSessions waits for a stable three-MON quorum whose OSD sessions
// include one with the leader and one with a peon, restarting the MON with the
// most OSD sessions, at most four times, until they do.
func (c *logAckCase) arrangeSessions(t *testing.T) logAckLayout {
	t.Helper()
	for attempt := 0; ; attempt++ {
		layout := c.stableLayout(t)
		if len(layout.Sessions) == 3 && layout.hasBothRoles() {
			t.Logf("MON_LOG_ACK layout: %s", layout)
			return layout
		}
		if attempt == 4 {
			t.Fatalf("no arrangement with OSD sessions on the leader and on a peon after %d restarts: %s", attempt, layout)
		}
		count, busiest := map[string]int{}, ""
		for _, id := range layout.Sessions {
			count[id.Mon]++
		}
		for mon, n := range count {
			if busiest == "" || n > count[busiest] {
				busiest = mon
			}
		}
		t.Logf("MON_LOG_ACK_ARRANGE attempt=%d %s restart=mon.%s", attempt, layout, busiest)
		for _, m := range c.monitors {
			if m.DaemonName != busiest {
				continue
			}
			stop := 30 * time.Second
			if err := m.Stop(c.lab.Ctx, &stop); err != nil {
				t.Fatal(err)
			}
			if err := m.Start(c.lab.Ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// stableLayout waits until readLayout reads the same layout twice in a row,
// five seconds apart. It is used only before the window.
func (c *logAckCase) stableLayout(t *testing.T) logAckLayout {
	t.Helper()
	var last error
	for deadline := time.Now().Add(3 * time.Minute); time.Now().Before(deadline); time.Sleep(time.Second) {
		layout, err := c.readLayout()
		if err != nil {
			last = err
			continue
		}
		time.Sleep(5 * time.Second)
		again, err := c.readLayout()
		if err == nil && again.equal(layout) {
			return layout
		}
		last = err
	}
	t.Fatalf("no stable three-MON layout: %v", last)
	return logAckLayout{}
}

// readLayout reads the leader, the election epoch and the OSD sessions once.
// All three MONs must report a quorum of three in one election epoch, and every
// OSD must have exactly one session.
func (c *logAckCase) readLayout() (logAckLayout, error) {
	var layout logAckLayout
	listings := map[string][]byte{}
	for _, m := range c.monitors {
		raw, err := m.AdminSocket(c.lab.Ctx, "mon_status")
		if err != nil {
			return logAckLayout{}, err
		}
		var s logAckMonStatus
		if err := json.Unmarshal(raw, &s); err != nil {
			return logAckLayout{}, err
		}
		if s.Name != m.DaemonName || s.ElectionEpoch <= 0 || (s.State != "leader" && s.State != "peon") || (s.State == "leader" && layout.Leader != "") || len(s.Quorum) != 3 || (layout.Epoch != 0 && s.ElectionEpoch != layout.Epoch) {
			return logAckLayout{}, fmt.Errorf("mon.%s: %s, quorum %v, election epoch %d", s.Name, s.State, s.Quorum, s.ElectionEpoch)
		}
		layout.Epoch = s.ElectionEpoch
		if s.State == "leader" {
			layout.Leader = s.Name
		}
		if listings[m.DaemonName], err = m.AdminSocket(c.lab.Ctx, "sessions"); err != nil {
			return logAckLayout{}, err
		}
	}
	var err error
	layout.Sessions, err = osdMonSessions(listings)
	if err == nil && (layout.Leader == "" || len(layout.Sessions) != 3) {
		err = fmt.Errorf("leader %q, OSD sessions %v", layout.Leader, layout.Sessions)
	}
	return layout, err
}

// scrubPurgedSnaps makes every OSD write entries to the cluster log.
func (c *logAckCase) scrubPurgedSnaps(t *testing.T) {
	t.Helper()
	for _, o := range c.osds {
		c.adminSocket(t, o, "scrub_purged_snaps")
	}
}

func (c *logAckCase) adminSocket(t *testing.T, daemon logAckDaemon, args ...string) {
	t.Helper()
	if out, err := daemon.ctr.AdminSocket(c.lab.Ctx, args...); err != nil {
		t.Fatalf("admin socket of %s %v: %v: %s", daemon.name, args, err, out)
	}
}

// containerLog reads a daemon container's whole log.
func (c *logAckCase) containerLog(t *testing.T, daemon logAckDaemon) []byte {
	t.Helper()
	r, err := daemon.ctr.Logs(c.lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	raw, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// logWindow is the part of the logs that the experiment judges.
type logWindow struct {
	*logAckCase
	layout logAckLayout
	// marker is the cluster log entry that begins the window.
	marker string
	// offsets are the lengths of the daemon logs before the window.
	offsets map[string]int
}

// openWindow starts the window once every daemon logs at debug level 10: from
// here on, an OSD's MON session change shows in its own log, and the route of
// each forwarded MLog in its peon's. The layout must still be the arranged one.
func (c *logAckCase) openWindow(t *testing.T, layout logAckLayout) *logWindow {
	t.Helper()
	for _, m := range c.mons {
		c.adminSocket(t, m, "config", "set", "debug_mon", "10")
	}
	for _, o := range c.osds {
		c.adminSocket(t, o, "config", "set", "debug_monc", "10")
	}
	w := &logWindow{logAckCase: c, layout: layout, marker: "tc-mon-log-ack-window-" + rand.Text(), offsets: map[string]int{}}
	for _, daemon := range slices.Concat(c.mons, c.osds) {
		w.offsets[daemon.name] = len(c.containerLog(t, daemon))
	}
	if now, err := c.readLayout(); err != nil || !now.equal(layout) {
		t.Fatalf("the layout changed before the window: %s: %v", now, err)
	}
	c.lab.Exec("ceph", "log", w.marker)
	return w
}

// since returns what daemon logged in the window.
func (w *logWindow) since(t *testing.T, daemon logAckDaemon) []byte {
	t.Helper()
	raw := w.containerLog(t, daemon)
	if len(raw) < w.offsets[daemon.name] {
		t.Fatalf("%s log truncated", daemon.name)
	}
	return raw[w.offsets[daemon.name]:]
}

// waitCommitted waits, at most a minute, until the leader has the scrub
// completion of every OSD in the cluster log, after the marker.
func (w *logWindow) waitCommitted(t *testing.T) {
	t.Helper()
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(time.Second) {
		out := w.lab.Exec("ceph", "log", "last", "200", "debug", "cluster", "--format", "json")
		missing, err := missingScrubCommits([]byte(out), w.marker, w.layout.Sessions)
		if err != nil {
			t.Fatal(err)
		}
		if len(missing) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("cluster log has no scrub completion for %v after %s", missing, w.marker)
		}
	}
}

// waitAcknowledged gives every OSD up to a minute to get its acknowledgement
// and trim its queue. An OSD that does not is the symptom, not a failure.
func (w *logWindow) waitAcknowledged(t *testing.T) {
	t.Helper()
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(2 * time.Second) {
		if !slices.ContainsFunc(w.osds, func(o logAckDaemon) bool {
			p := readLogClientProgress(w.since(t, o), o.name)
			return p.Sent == 0 || p.Acked < p.Sent || p.Trimmed < p.Sent
		}) {
			return
		}
	}
}

// observe reads the logs of the window and then the layout again.
func (w *logWindow) observe(t *testing.T) logAckObservation {
	t.Helper()
	got := logAckObservation{Before: w.layout, Progress: map[string]logClientProgress{}, Transitions: map[string][]string{}, PeonLogs: map[string][]byte{}}
	for _, o := range w.osds {
		raw := w.since(t, o)
		got.Progress[o.name] = readLogClientProgress(raw, o.name)
		if found := monClientTransitions(raw); len(found) != 0 {
			got.Transitions[o.name] = found
		}
	}
	lost := map[string][]string{}
	for i, m := range w.monitors {
		if m.DaemonName != w.layout.Leader {
			raw := w.since(t, w.mons[i])
			got.PeonLogs[m.DaemonName], lost[w.mons[i].name] = raw, lostRoutedAcks(raw)
		}
	}
	got.After, got.AfterErr = w.readLayout()
	receipt, _ := json.Marshal(map[string]any{"layout": got.Before.String(), "progress": got.Progress,
		"routes": got.routes(), "transitions": got.Transitions, "lost_routed_acks": lost})
	t.Logf("MON_LOG_ACK_RECEIPT %s", receipt)
	return got
}
