package log_ack_peon

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

// monStatus is the part of a MON's local mon_status that the test needs.
type monStatus struct {
	Name          string `json:"name"`
	State         string `json:"state"`
	Rank          int    `json:"rank"`
	Quorum        []int  `json:"quorum"`
	ElectionEpoch int    `json:"election_epoch"`
}

// session is one session of a MON's admin socket sessions listing.
type session struct {
	Name       string `json:"name"`
	EntityName string `json:"entity_name"`
	ConType    string `json:"con_type"`
	GlobalID   uint64 `json:"global_id"`
}

// sessionID is one OSD's MON session: the MON and the session's
// global_id, so a new session with the same MON is a different session.
type sessionID struct {
	Mon      string
	GlobalID uint64
}

func (id sessionID) String() string { return fmt.Sprintf("mon.%s#%d", id.Mon, id.GlobalID) }

// osdMonSessions maps each OSD named in the MONs' sessions listings to its
// session. An OSD listed by two MONs, or twice by one, is reported: its
// session is moving, and the arrangement cannot be used.
func osdMonSessions(listings map[string][]byte) (map[string]sessionID, error) {
	owners := map[string]sessionID{}
	names := make([]string, 0, len(listings))
	for mon := range listings {
		names = append(names, mon)
	}
	slices.Sort(names)
	for _, mon := range names {
		var sessions []session
		if err := json.Unmarshal(listings[mon], &sessions); err != nil {
			return nil, fmt.Errorf("mon.%s sessions: %w", mon, err)
		}
		for _, s := range sessions {
			if s.ConType != "osd" {
				continue
			}
			if s.GlobalID == 0 || s.EntityName == "" {
				return nil, fmt.Errorf("incomplete session on mon.%s", mon)
			}
			if other, ok := owners[s.EntityName]; ok {
				return nil, fmt.Errorf("%s has sessions %s and mon.%s#%d", s.EntityName, other, mon, s.GlobalID)
			}
			owners[s.EntityName] = sessionID{Mon: mon, GlobalID: s.GlobalID}
		}
	}
	return owners, nil
}

// sessionRole is how an OSD reaches the leader: directly, or through a peon.
func sessionRole(sessionMon, leader string) string {
	if sessionMon == leader {
		return "leader"
	}
	return "peon"
}

// monLayout is who leads the MONs and where the OSDs have their sessions.
type monLayout struct {
	Leader   string
	Epoch    int
	Sessions map[string]sessionID
}

func (l monLayout) equal(other monLayout) bool {
	return l.Leader == other.Leader && l.Epoch == other.Epoch && maps.Equal(l.Sessions, other.Sessions)
}

func (l monLayout) role(entity string) string {
	return sessionRole(l.Sessions[entity].Mon, l.Leader)
}

// hasBothRoles reports whether one OSD reaches the leader directly and one
// through a peon.
func (l monLayout) hasBothRoles() bool {
	roles := map[string]bool{}
	for entity := range l.Sessions {
		roles[l.role(entity)] = true
	}
	return roles["leader"] && roles["peon"]
}

func (l monLayout) String() string {
	return fmt.Sprintf("leader mon.%s, election epoch %d, sessions %v", l.Leader, l.Epoch, l.Sessions)
}

// daemon is a MON or an OSD by the name of its entity.
type daemon struct {
	name string
	ctr  interface {
		AdminSocket(context.Context, ...string) ([]byte, error)
		Logs(context.Context) (io.ReadCloser, error)
	}
}

// daemons are the three MONs and the three OSDs of the cluster. monitors are the
// containers of mons, in the same order.
type daemons struct {
	monitors   []*ceph.MonitorContainer
	mons, osds []daemon
}

func findDaemons(lab *harness.Lab) daemons {
	lab.T.Helper()
	var d daemons
	var err error
	if d.monitors, err = lab.Cluster.Monitors(lab.Ctx); err != nil || len(d.monitors) != 3 {
		lab.T.Fatalf("got %d monitors: %v", len(d.monitors), err)
	}
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil || len(osds) != 3 {
		lab.T.Fatalf("got %d OSDs: %v", len(osds), err)
	}
	for _, m := range d.monitors {
		d.mons = append(d.mons, daemon{"mon." + m.DaemonName, m})
	}
	for _, o := range osds {
		d.osds = append(d.osds, daemon{fmt.Sprintf("osd.%d", o.ID), o})
	}
	return d
}

// arrangeSessions waits for a stable three-MON quorum whose OSD sessions
// include one with the leader and one with a peon, restarting the MON with the
// most OSD sessions, at most four times, until they do.
func arrangeSessions(lab *harness.Lab, d daemons) monLayout {
	lab.T.Helper()
	for attempt := 0; ; attempt++ {
		layout := stableLayout(lab, d)
		if len(layout.Sessions) == 3 && layout.hasBothRoles() {
			lab.T.Logf("MON_LOG_ACK layout: %s", layout)
			return layout
		}
		if attempt == 4 {
			lab.T.Fatalf("condition not established: no arrangement with OSD sessions on the leader and on a peon after %d restarts: %s", attempt, layout)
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
		lab.T.Logf("MON_LOG_ACK_ARRANGE attempt=%d %s restart=mon.%s", attempt, layout, busiest)
		for _, m := range d.monitors {
			if m.DaemonName != busiest {
				continue
			}
			stop := 30 * time.Second
			if err := m.Stop(lab.Ctx, &stop); err != nil {
				lab.T.Fatal(err)
			}
			if err := m.Start(lab.Ctx); err != nil {
				lab.T.Fatal(err)
			}
		}
	}
}

// stableLayout waits until readLayout reads the same layout twice in a row,
// five seconds apart. It is used only before the window.
func stableLayout(lab *harness.Lab, d daemons) monLayout {
	lab.T.Helper()
	var last error
	for deadline := time.Now().Add(3 * time.Minute); time.Now().Before(deadline); time.Sleep(time.Second) {
		layout, err := readLayout(lab, d)
		if err != nil {
			last = err
			continue
		}
		time.Sleep(5 * time.Second)
		again, err := readLayout(lab, d)
		if err == nil && again.equal(layout) {
			return layout
		}
		last = err
	}
	lab.T.Fatalf("condition not established: no stable three-MON layout: %v", last)
	return monLayout{}
}

// readLayout reads the leader, the election epoch and the OSD sessions once.
// All three MONs must report a quorum of three in one election epoch, and every
// OSD must have exactly one session.
func readLayout(lab *harness.Lab, d daemons) (monLayout, error) {
	var layout monLayout
	listings := map[string][]byte{}
	for _, m := range d.monitors {
		raw, err := m.AdminSocket(lab.Ctx, "mon_status")
		if err != nil {
			return monLayout{}, err
		}
		var s monStatus
		if err := json.Unmarshal(raw, &s); err != nil {
			return monLayout{}, err
		}
		if s.Name != m.DaemonName || s.ElectionEpoch <= 0 || (s.State != "leader" && s.State != "peon") || (s.State == "leader" && layout.Leader != "") || len(s.Quorum) != 3 || (layout.Epoch != 0 && s.ElectionEpoch != layout.Epoch) {
			return monLayout{}, fmt.Errorf("mon.%s: %s, quorum %v, election epoch %d", s.Name, s.State, s.Quorum, s.ElectionEpoch)
		}
		layout.Epoch = s.ElectionEpoch
		if s.State == "leader" {
			layout.Leader = s.Name
		}
		if listings[m.DaemonName], err = m.AdminSocket(lab.Ctx, "sessions"); err != nil {
			return monLayout{}, err
		}
	}
	var err error
	layout.Sessions, err = osdMonSessions(listings)
	if err == nil && (layout.Leader == "" || len(layout.Sessions) != 3) {
		err = fmt.Errorf("leader %q, OSD sessions %v", layout.Leader, layout.Sessions)
	}
	return layout, err
}

func adminSocket(lab *harness.Lab, d daemon, args ...string) {
	lab.T.Helper()
	if out, err := d.ctr.AdminSocket(lab.Ctx, args...); err != nil {
		lab.T.Fatalf("admin socket of %s %v: %v: %s", d.name, args, err, out)
	}
}
