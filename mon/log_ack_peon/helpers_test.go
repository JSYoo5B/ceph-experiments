package log_ack_peon

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// Lines of a Tentacle 20.2.4 run.
const (
	logAckOSDLog = `2026-11-01T00:07:48.886+0000 ffffa68c3f00 10 log_client  log_queue is 5 last_log 5 sent 3 num 5 unsent 2 sending 2
2026-11-01T00:07:48.886+0000 ffffa68c3f00 10 log_client  will send 2026-11-01T00:07:48.323283+0000 osd.0 (osd.0) 4 : cluster [DBG] purged_snaps scrub starts
2026-11-01T00:07:48.886+0000 ffffa68c3f00 10 log_client  will send 2026-11-01T00:07:48.323308+0000 osd.0 (osd.0) 5 : cluster [DBG] purged_snaps scrub ok
`
	logAckPeonLog = `2026-11-01T00:08:12.146+0000 ffff8c719a80 10 mon.b@1(peon) e3 forward_request 198 request log(1 entries from seq 34 at 2026-11-01T00:08:11.686534+0000) features 4541880224203014143
2026-11-01T00:08:12.147+0000 ffff8c719a80 10 mon.b@1(peon) e3 handle_route tid 198 null
2026-11-01T00:08:12.981+0000 ffff8c719a80 10 mon.b@1(peon) e3 handle_route tid 198 log(last 34)
2026-11-01T00:08:12.981+0000 ffff8c719a80 10 mon.b@1(peon) e3  don't have routed request tid 198
2026-11-01T00:08:13.691+0000 ffff8c719a80 10 mon.b@1(peon) e3 forward_request 199 request monmgrreport(gid 4161, 0 checks, 0 progress events) features 4541880224203014143
2026-11-01T00:08:13.691+0000 ffff8c719a80 10 mon.b@1(peon) e3 handle_route tid 199 null
`
)

func TestReadProgress(t *testing.T) {
	if got := readProgress([]byte(logAckOSDLog), "osd.0"); got != (osdProgress{Sent: 5}) {
		t.Fatalf("unacknowledged entries: %+v", got)
	}
	acked := logAckOSDLog + "2026-11-01T00:07:49.101+0000 ffffa68c3f00 10 log_client handle_log_ack log(last 5)\n"
	if got := readProgress([]byte(acked), "osd.0"); got != (osdProgress{Sent: 5, Acked: 5, Acks: 1}) {
		t.Fatalf("acknowledged entries: %+v", got)
	}
	if got := readProgress([]byte(logAckOSDLog), "osd.1"); got.Sent != 0 {
		t.Fatalf("another daemon's entries were counted: %+v", got)
	}
}

func TestLostRoutedAcks(t *testing.T) {
	if got := lostRoutedAcks([]byte(logAckPeonLog)); !slices.Equal(got, []string{"198:34"}) {
		t.Fatalf("lost acks %v", got)
	}
	delivered := "2026-11-01T00:08:12.981+0000 ffff8c719a80 10 mon.b@1(peon) e3 handle_route tid 198 log(last 34)\n"
	if got := lostRoutedAcks([]byte(delivered)); len(got) != 0 {
		t.Fatalf("a delivered ack was reported lost: %v", got)
	}
}

func TestOSDMonSessions(t *testing.T) {
	listings := map[string][]byte{
		"a": []byte(`[{"name":"mon.1","entity_name":"","con_type":"mon"},{"name":"osd.1","entity_name":"osd.1","con_type":"osd","global_id":14125}]`),
		"b": []byte(`[{"name":"osd.0","entity_name":"osd.0","con_type":"osd","global_id":14128},{"name":"mgr.4161","entity_name":"mgr.a","con_type":"mgr"}]`),
	}
	got, err := osdMonSessions(listings)
	if err != nil || len(got) != 2 || got["osd.0"] != (sessionID{"b", 14128}) || got["osd.1"] != (sessionID{"a", 14125}) {
		t.Fatalf("sessions %v: %v", got, err)
	}
	if sessionRole("a", "a") != "leader" || sessionRole("b", "a") != "peon" {
		t.Fatal("roles")
	}
	// A new session with the same MON is another layout.
	renewed := map[string][]byte{"a": listings["a"], "b": []byte(`[{"name":"osd.0","entity_name":"osd.0","con_type":"osd","global_id":14126}]`)}
	if again, err := osdMonSessions(renewed); err != nil || fmt.Sprint(again) == fmt.Sprint(got) {
		t.Fatalf("a renewed session gave the same layout: %v %v", again, err)
	}
	listings["c"] = []byte(`[{"name":"osd.0","entity_name":"osd.0","con_type":"osd"}]`)
	if _, err := osdMonSessions(listings); err == nil {
		t.Fatal("an OSD with two sessions was accepted")
	}
}

// An OSD on peon b that hunts, is acknowledged by the leader a, and returns to
// b: the MonClient lines show it although the final layout looks unchanged.
const logAckRehuntLog = `2026-11-01T00:09:01.100+0000 ffffa68c3f00 10 monclient: ms_handle_reset current mon v2:172.19.0.4:3300/0
2026-11-01T00:09:01.100+0000 ffffa68c3f00 10 monclient: _reopen_session rank -1
2026-11-01T00:09:01.101+0000 ffffa68c3f00 10 monclient: picked mon.a con 0xaaaa addr [v2:172.19.0.2:3300/0,v1:172.19.0.2:6789/0]
2026-11-01T00:09:01.120+0000 ffffa68c3f00  1 monclient: found mon.a
2026-11-01T00:09:01.300+0000 ffffa68c3f00 10 log_client handle_log_ack log(last 5)
2026-11-01T00:09:02.000+0000 ffffa68c3f00 10 monclient: _reopen_session rank -1
2026-11-01T00:09:02.010+0000 ffffa68c3f00  1 monclient: found mon.b
`

func TestMonClientTransitions(t *testing.T) {
	if got := monClientTransitions([]byte(logAckOSDLog)); len(got) != 0 {
		t.Fatalf("a steady session reported transitions: %v", got)
	}
	if got := monClientTransitions([]byte(logAckRehuntLog)); len(got) != 6 {
		t.Fatalf("a peon -> leader -> peon transition: %v", got)
	}
}

func TestRoutedLogAck(t *testing.T) {
	forwarded := `2026-11-01T00:08:12.146+0000 ffff8c719a80 10 mon.b@1(peon).log v49 preprocess_query log(2 entries from seq 4 at 2026-11-01T00:08:11.686534+0000) from osd.0 172.19.0.8:0/1
2026-11-01T00:08:12.146+0000 ffff8c719a80 10 mon.b@1(peon) e3 forward_request 198 request log(2 entries from seq 4 at 2026-11-01T00:08:11.686534+0000) features 4541880224203014143
2026-11-01T00:08:12.147+0000 ffff8c719a80 10 mon.b@1(peon) e3 handle_route tid 198 null
`
	delivered := forwarded + "2026-11-01T00:08:12.981+0000 ffff8c719a80 10 mon.b@1(peon) e3 handle_route tid 198 log(last 5)\n"
	if tid, why := routedLogAck([]byte(strings.Replace(delivered, "handle_route tid 198 null", "", 1)), "osd.0", 5, false); tid != "198" || why != "" {
		t.Fatalf("a routed ack: %q %q", tid, why)
	}
	discarded := delivered + "2026-11-01T00:08:12.981+0000 ffff8c719a80 10 mon.b@1(peon) e3  don't have routed request tid 198\n"
	if tid, _ := routedLogAck([]byte(discarded), "osd.0", 5, false); tid != "" {
		t.Fatal("a discarded ack was bound")
	}
	if tid, _ := routedLogAck([]byte(delivered), "osd.0", 6, false); tid != "" {
		t.Fatal("an ack below the sent sequence was bound")
	}
	if tid, _ := routedLogAck([]byte(delivered), "osd.2", 5, false); tid != "" {
		t.Fatal("another OSD's route was bound")
	}
	// Acknowledged by the leader after a rehunt: nothing routed through b.
	if tid, why := routedLogAck([]byte(forwarded), "osd.0", 5, false); tid != "" || why == "" {
		t.Fatalf("an ack that never came through the peon: %q %q", tid, why)
	}
}

// examine makes the checks of the test and returns the OSDs whose acknowledgement was
// discarded.
func examine(o observation) ([]string, error) {
	discarded, _, err := o.peonAcks()
	if err := errors.Join(o.checkLayout(), o.checkQueues(), err); err != nil {
		return nil, err
	}
	return discarded, nil
}

func TestPeonAcksNeedAnObservedCoveringRoute(t *testing.T) {
	const targetQuery = "preprocess_query log(2 entries from seq 4 at sample) from osd.0 address "
	const forward = "forward_request 198 request log(2 entries from seq 4 at sample)"
	const ack = "handle_route tid 198 log(last 5)"
	const empty = "handle_route tid 198 null\n"
	const discard = "don't have routed request tid 198"
	layout := monLayout{Leader: "a", Epoch: 4, Sessions: map[string]sessionID{"osd.0": {Mon: "b"}, "osd.1": {Mon: "a"}}}
	for _, test := range []struct {
		name           string
		progress       osdProgress
		log            string
		wantReproduced bool
		wantError      bool
	}{
		{"missing send", osdProgress{}, targetQuery + forward + ack + discard, false, true},
		{"outstanding with no routed reply", osdProgress{Sent: 5}, targetQuery + forward, false, true},
		{"unrelated route", osdProgress{Sent: 5}, strings.Replace(targetQuery, "osd.0", "osd.2", 1) + forward + ack + discard, false, true},
		{"discard below sent sequence", osdProgress{Sent: 6}, targetQuery + forward + ack + discard, false, true},
		{"client outstanding but route delivered", osdProgress{Sent: 5}, targetQuery + forward + ack, false, true},
		{"missing empty reply", osdProgress{Sent: 5}, targetQuery + forward + ack + discard, false, true},
		{"late empty reply", osdProgress{Sent: 5}, targetQuery + forward + ack + empty + discard, false, true},
		{"ACK without trim", osdProgress{Sent: 5, Acked: 5}, targetQuery + forward + ack, false, true},
		{"trim without ACK", osdProgress{Sent: 5, Trimmed: 5}, targetQuery + forward + empty + ack + discard, false, true},
		{"attributed covering discard", osdProgress{Sent: 5}, targetQuery + forward + empty + ack + discard, true, false},
		{"acknowledged through the peon", osdProgress{Sent: 5, Acked: 5, Trimmed: 5}, targetQuery + forward + ack, false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			progress := map[string]osdProgress{"osd.0": test.progress, "osd.1": {Sent: 5, Acked: 5, Trimmed: 5}}
			discarded, err := examine(observation{Before: layout, After: layout, Progress: progress, PeonLogs: map[string][]byte{"b": []byte(test.log)}})
			if (err != nil) != test.wantError || (len(discarded) != 0) != test.wantReproduced {
				t.Fatalf("discarded %v, error %v", discarded, err)
			}
		})
	}
}

func TestCommittedScrubsMustFollowThisWindowsMarker(t *testing.T) {
	const first = `{"name":"osd.0","rank":"osd.0","channel":"cluster","message":"purged_snaps scrub ok"}`
	const second = `{"name":"osd.1","rank":"osd.1","channel":"cluster","message":"purged_snaps scrub ok"}`
	const marker = `{"channel":"cluster","message":"window-b"}`
	sessions := map[string]sessionID{"osd.0": {"a", 1}, "osd.1": {"b", 2}}
	for _, tc := range []struct {
		name          string
		log           string
		want          []string
		markerMissing bool
	}{
		{"prior-window", "[" + first + "," + second + "," + marker + "]", []string{"osd.0", "osd.1"}, false},
		{"one-current", "[" + first + "," + marker + "," + second + "]", []string{"osd.0"}, false},
		{"all-current", "[" + marker + "," + first + "," + second + "]", nil, false},
		{"marker-rolled-out", "[" + first + "," + second + "]", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			missing, err := missingScrubCommits([]byte(tc.log), "window-b", sessions)
			if (err != nil) != tc.markerMissing || !slices.Equal(missing, tc.want) {
				t.Fatalf("missing %v, error %v", missing, err)
			}
		})
	}
}

const logAckDeliveredRoute = "preprocess_query log(1 entries from seq 5 at sample) from osd.1 address\n" +
	"forward_request 198 request log(1 entries from seq 5 at sample)\nhandle_route tid 198 log(last 5)"

func TestLeaderControl(t *testing.T) {
	onLeader, onPeon := sessionID{"a", 1}, sessionID{"b", 2}
	both := map[string]sessionID{"osd.0": onLeader, "osd.1": onPeon}
	complete := osdProgress{Sent: 5, Acked: 5, Trimmed: 5}
	for _, tc := range []struct {
		name     string
		sessions map[string]sessionID
		leader   osdProgress
	}{
		{"no leader", map[string]sessionID{"osd.1": onPeon}, complete},
		{"no peon", map[string]sessionID{"osd.0": onLeader}, complete},
		{"leader outstanding", both, osdProgress{Sent: 5}},
		{"leader queue untrimmed", both, osdProgress{Sent: 5, Acked: 5}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			layout := monLayout{Leader: "a", Epoch: 4, Sessions: tc.sessions}
			progress := map[string]osdProgress{"osd.0": tc.leader, "osd.1": complete}
			if _, err := examine(observation{Before: layout, After: layout, Progress: progress, PeonLogs: map[string][]byte{"b": []byte(logAckDeliveredRoute)}}); err == nil {
				t.Fatal("accepted invalid control")
			}
		})
	}
}

func TestCheckLayoutRefusesAChangedWindow(t *testing.T) {
	layout := func(leader string, epoch int, peonSession uint64) monLayout {
		return monLayout{Leader: leader, Epoch: epoch, Sessions: map[string]sessionID{"osd.0": {"a", 1}, "osd.1": {"b", peonSession}}}
	}
	complete := osdProgress{Sent: 5, Acked: 5, Trimmed: 5}
	for _, tc := range []struct {
		name    string
		change  func(*observation)
		invalid bool
	}{
		{"unchanged", func(*observation) {}, false},
		{"another leader", func(o *observation) { o.After = layout("c", 4, 2) }, true},
		{"another election epoch", func(o *observation) { o.After = layout("a", 6, 2) }, true},
		{"a renewed session", func(o *observation) { o.After = layout("a", 4, 3) }, true},
		{"a session transition", func(o *observation) { o.Transitions = map[string][]string{"osd.1": {"found mon.b"}} }, true},
		{"the layout could not be read", func(o *observation) { o.AfterErr = errors.New("timed out") }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := observation{Before: layout("a", 4, 2), After: layout("a", 4, 2),
				Progress: map[string]osdProgress{"osd.0": complete, "osd.1": complete}, PeonLogs: map[string][]byte{"b": []byte(logAckDeliveredRoute)}}
			tc.change(&got)
			if discarded, err := examine(got); (err != nil) != tc.invalid || len(discarded) != 0 {
				t.Fatalf("discarded %v, error %v", discarded, err)
			}
		})
	}
}
