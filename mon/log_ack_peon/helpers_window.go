package log_ack_peon

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// window is the part of the logs that the experiment reads.
type window struct {
	daemons
	layout monLayout
	// marker is the cluster log entry that begins the window.
	marker string
	// offsets are the lengths of the daemon logs before the window.
	offsets map[string]int
}

// openWindow starts the window. Every daemon must log at debug level 10 by then: from
// here on, an OSD's MON session change shows in its own log, and the route of
// each forwarded MLog in its peon's. The layout must still be the arranged one.
func openWindow(lab *harness.Lab, d daemons, layout monLayout) *window {
	lab.T.Helper()
	w := &window{daemons: d, layout: layout, marker: "tc-mon-log-ack-window-" + rand.Text(), offsets: map[string]int{}}
	for _, daemon := range slices.Concat(d.mons, d.osds) {
		w.offsets[daemon.name] = len(containerLog(lab, daemon))
	}
	if now, err := readLayout(lab, d); err != nil || !now.equal(layout) {
		lab.T.Fatalf("condition not established: the layout changed before the window: %s: %v", now, err)
	}
	lab.Exec("ceph", "log", w.marker)
	return w
}

// containerLog reads a daemon container's whole log.
func containerLog(lab *harness.Lab, d daemon) []byte {
	lab.T.Helper()
	r, err := d.ctr.Logs(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	raw, err := io.ReadAll(r)
	if err != nil {
		lab.T.Fatal(err)
	}
	return raw
}

// since returns what the daemon logged in the window.
func (w *window) since(lab *harness.Lab, d daemon) []byte {
	lab.T.Helper()
	raw := containerLog(lab, d)
	if len(raw) < w.offsets[d.name] {
		lab.T.Fatalf("%s log truncated", d.name)
	}
	return raw[w.offsets[d.name]:]
}

// waitCommitted waits, at most a minute, until the leader has the scrub
// completion of every OSD in the cluster log, after the marker.
func (w *window) waitCommitted(lab *harness.Lab) {
	lab.T.Helper()
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(time.Second) {
		out := lab.Exec("ceph", "log", "last", "200", "debug", "cluster", "--format", "json")
		missing, err := missingScrubCommits([]byte(out), w.marker, w.layout.Sessions)
		if err != nil {
			lab.T.Fatal(err)
		}
		if len(missing) == 0 {
			return
		}
		if time.Now().After(deadline) {
			lab.T.Fatalf("condition not established: the cluster log has no scrub completion for %v after %s", missing, w.marker)
		}
	}
}

// waitAcknowledged gives every OSD up to a minute to get its acknowledgement
// and trim its queue. An OSD that does not is the symptom, not a failure.
func (w *window) waitAcknowledged(lab *harness.Lab) {
	lab.T.Helper()
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(2 * time.Second) {
		if !slices.ContainsFunc(w.osds, func(o daemon) bool {
			p := readProgress(w.since(lab, o), o.name)
			return p.Sent == 0 || p.Acked < p.Sent || p.Trimmed < p.Sent
		}) {
			return
		}
	}
}

// observe reads the logs of the window and then the layout again.
func (w *window) observe(lab *harness.Lab) observation {
	lab.T.Helper()
	got := observation{Before: w.layout, Progress: map[string]osdProgress{}, Transitions: map[string][]string{}, PeonLogs: map[string][]byte{}}
	for _, o := range w.osds {
		raw := w.since(lab, o)
		got.Progress[o.name] = readProgress(raw, o.name)
		if found := monClientTransitions(raw); len(found) != 0 {
			got.Transitions[o.name] = found
		}
	}
	lost := map[string][]string{}
	for i, m := range w.monitors {
		if m.DaemonName != w.layout.Leader {
			raw := w.since(lab, w.mons[i])
			got.PeonLogs[m.DaemonName], lost[w.mons[i].name] = raw, lostRoutedAcks(raw)
		}
	}
	got.After, got.AfterErr = readLayout(lab, w.daemons)
	receipt, _ := json.Marshal(map[string]any{"layout": got.Before.String(), "progress": got.Progress,
		"routes": got.routes(), "transitions": got.Transitions, "lost_routed_acks": lost})
	lab.T.Logf("MON_LOG_ACK_RECEIPT %s", receipt)
	return got
}

// observation is what the window left.
type observation struct {
	// Before and After are the layouts around the window. AfterErr says why
	// After could not be read.
	Before, After monLayout
	AfterErr      error
	// Transitions are the MON session changes in the OSD logs, by OSD.
	Transitions map[string][]string
	// Progress is by OSD, PeonLogs by the MON's name.
	Progress map[string]osdProgress
	PeonLogs map[string][]byte
}

// route finds the forwarded request that explains whether the OSD entity on a
// peon got its acknowledgement, as routedLogAck does.
func (o observation) route(entity string) (tid, why string) {
	p := o.Progress[entity]
	return routedLogAck(o.PeonLogs[o.Before.Sessions[entity].Mon], entity, p.Sent, p.Acked < p.Sent)
}

// routes describes the route of every OSD on a peon for the log.
func (o observation) routes() map[string]string {
	routes := map[string]string{}
	for entity, session := range o.Before.Sessions {
		if o.Before.role(entity) == "leader" {
			continue
		}
		p := o.Progress[entity]
		tid, why := o.route(entity)
		switch {
		case why != "":
			routes[entity] = "unexplained through mon." + session.Mon + ": " + why
		case p.Acked < p.Sent:
			routes[entity] = "discarded by mon." + session.Mon + " tid " + tid
		default:
			routes[entity] = "acknowledged through mon." + session.Mon + " tid " + tid
		}
	}
	return routes
}

// checkLayout returns an error if an OSD's MON session changed in the window, even to return
// to the same MON, or if the leader or the election epoch did. The layout must have both roles.
func (o observation) checkLayout() error {
	if o.AfterErr != nil || len(o.Transitions) != 0 || !o.After.equal(o.Before) {
		return fmt.Errorf("the window changed, so the comparison is invalid: %s, then %s, session transitions %v: %v", o.Before, o.After, o.Transitions, o.AfterErr)
	}
	if !o.Before.hasBothRoles() {
		return fmt.Errorf("need both leader and peon sessions: %s", o.Before)
	}
	return nil
}

// checkQueues returns an error unless every OSD has sent entries and has trimmed those that
// were acknowledged. With the leader these must be all.
func (o observation) checkQueues() error {
	for _, entity := range slices.Sorted(maps.Keys(o.Before.Sessions)) {
		p := o.Progress[entity]
		if p.Trimmed != p.Acked || p.Acked > p.Sent {
			return fmt.Errorf("%s inconsistent send, ACK and trim: %+v", entity, p)
		}
		if p.Sent == 0 {
			return fmt.Errorf("%s has no observed log send", entity)
		}
		if o.Before.role(entity) == "leader" && p.Acked < p.Sent {
			return fmt.Errorf("leader-connected %s was not acknowledged through sequence %d", entity, p.Sent)
		}
	}
	return nil
}

// peonAcks returns the OSDs whose acknowledgement a peon discarded, and those to which a peon
// delivered it. The log of the peon must explain what each OSD on a peon got.
func (o observation) peonAcks() (discarded, delivered []string, err error) {
	for _, entity := range slices.Sorted(maps.Keys(o.Before.Sessions)) {
		if o.Before.role(entity) == "leader" {
			continue
		}
		if _, why := o.route(entity); why != "" {
			return nil, nil, fmt.Errorf("%s through mon.%s: %s", entity, o.Before.Sessions[entity].Mon, why)
		}
		if p := o.Progress[entity]; p.Acked < p.Sent {
			discarded = append(discarded, entity)
		} else {
			delivered = append(delivered, entity)
		}
	}
	return discarded, delivered, nil
}

func requireSameLayout(t *testing.T, o observation) {
	t.Helper()
	if err := o.checkLayout(); err != nil {
		t.Fatalf("condition not established: %v", err)
	}
}

func requireAcknowledgedByLeader(t *testing.T, o observation) {
	t.Helper()
	if err := o.checkQueues(); err != nil {
		t.Fatalf("control not established: %v", err)
	}
}

func readPeonAcks(t *testing.T, o observation) (discarded, delivered []string) {
	t.Helper()
	discarded, delivered, err := o.peonAcks()
	if err != nil {
		t.Fatalf("the route of an acknowledgement does not explain what the OSD got: %v", err)
	}
	return discarded, delivered
}
