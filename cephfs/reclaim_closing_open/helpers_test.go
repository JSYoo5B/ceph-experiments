package reclaim_closing_open

import (
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

const target, reclaimer = 4217, 4225

// Lines of the MDS log as Tentacle 20.2.2 and 20.2.3 write them at debug_mds 10, with
// shortened addresses and pointers.
const (
	openLine    = "3 mds.0.server handle_client_session client_session(request_open) from client.4225"
	closeLine   = "3 mds.0.server handle_client_session client_session(request_close) from client.4225"
	journalLine = "10 mds.0.server journal_close_session : client.4225 192.0.2.7:0/1 pending_prealloc_inos []"
	loggedLine  = "10 mds.0.server _session_logged client.4225 192.0.2.7:0/1 state_seq 3 close 4 inos_to_free [] inotablev 0 inos_to_purge []"
	removedLine = "10 mds.0.sessionmap remove_session s=0x5f name=client.4225"
	refusedLine = "0 log_channel(cluster) log [WRN] : client session with duplicated session uuid 'closing-open' denied (client.4225 192.0.2.7:0/1)"
)

var (
	affectedLog  = sessionLog{openLine, closeLine, journalLine, refusedLine, loggedLine, removedLine}
	correctedLog = sessionLog{openLine, closeLine, journalLine, openLine, loggedLine, removedLine, openLine}
)

func TestSessionLines(t *testing.T) {
	for _, line := range slices.Concat(affectedLog, correctedLog) {
		if !sessionLine.MatchString(line) {
			t.Errorf("not a line about sessions: %s", line)
		}
	}
}

func TestRefusedAsDuplicate(t *testing.T) {
	for name, c := range map[string]struct {
		log  sessionLog
		want bool
	}{
		"refused":                  {affectedLog, true},
		"not refused":              {correctedLog, false},
		"another UUID":             {sessionLog{closeLine, strings.Replace(refusedLine, uuid, "other", 1)}, false},
		"another client":           {sessionLog{closeLine, strings.Replace(refusedLine, "client.4225", "client.4226", 1)}, false},
		"before the close":         {sessionLog{refusedLine, openLine, closeLine, loggedLine}, false},
		"refused after a success":  {append(slices.Clone(correctedLog), refusedLine), true},
		"no line about this close": {sessionLog{refusedLine}, false},
	} {
		if got := c.log.refusedAsDuplicate(reclaimer, uuid); got != c.want {
			t.Errorf("%s: got %t", name, got)
		}
	}
}

func TestOpenedAfterClose(t *testing.T) {
	// A client whose ID begins with that of the reclaimer is another one.
	longer := make(sessionLog, len(correctedLog))
	for i, line := range correctedLog {
		longer[i] = strings.Replace(line, "client.4225", "client.42251", 1)
	}
	for name, c := range map[string]struct {
		log    sessionLog
		client uint64
		want   bool
	}{
		"opened again":                       {correctedLog, reclaimer, true},
		"refused":                            {affectedLog, reclaimer, false},
		"not opened again":                   {correctedLog[:6], reclaimer, false},
		"opened twice before the close ends": {sessionLog{closeLine, openLine, openLine, loggedLine}, reclaimer, false},
		"a longer ID":                        {longer, reclaimer, false},
		"the longer ID itself":               {longer, 42251, true},
	} {
		if got := c.log.openedAfterClose(c.client); got != c.want {
			t.Errorf("%s: got %t", name, got)
		}
	}
}

// pausedReclaim is a reclaim during a pause whose mount still waits at the end of the pause
// and then succeeds.
func pausedReclaim() reclaim {
	return reclaim{
		Target: target, Reclaimer: reclaimer,
		AfterTarget:    sessions{{target, "open", uuid}},
		AfterReset:     sessions{{reclaimer, "open", ""}},
		OSDFlags:       []string{"pauserd", "pausewr", "sortbitwise"},
		AdoptionTook:   10,
		AfterAdoption:  sessions{{reclaimer, "closing", ""}},
		BeforeUnpause:  &pending{Sessions: sessions{{reclaimer, "closing", ""}}},
		AfterMount:     sessions{{reclaimer, "open", uuid}},
		ReclaimerLines: []string{"1 client.4225 1 mds(s) did not respond to session close -- timing out."},
	}
}

func TestReclaimConditions(t *testing.T) {
	check := func(r reclaim) error {
		if err := checkReclaimed(r, uuid); err != nil {
			return err
		}
		return checkStillClosing(r, 10*time.Second)
	}
	if err := check(pausedReclaim()); err != nil {
		t.Error(err)
	}
	for name, change := range map[string]func(*reclaim){
		"not paused":                      func(r *reclaim) { r.OSDFlags = []string{"pauserd"} },
		"the close was answered":          func(r *reclaim) { r.AdoptionTook = 0.5 },
		"the client logged no timeout":    func(r *reclaim) { r.ReclaimerLines = nil },
		"the session does not close":      func(r *reclaim) { r.AfterAdoption = nil },
		"the target has another UUID":     func(r *reclaim) { r.AfterTarget[0].UUID = "" },
		"the target still has a session":  func(r *reclaim) { r.AfterReset = append(r.AfterReset, session{target, "open", uuid}) },
		"the reclaimer has the UUID":      func(r *reclaim) { r.AfterReset[0].UUID = uuid },
		"both are the same client":        func(r *reclaim) { r.Reclaimer = target },
		"the reclaimer has no session ID": func(r *reclaim) { r.Reclaimer = 0 },
	} {
		r := pausedReclaim()
		change(&r)
		if check(r) == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestMountResult(t *testing.T) {
	result := func(errno syscall.Errno) *int { n := -int(errno); return &n }
	refused := func(r *reclaim) {
		r.MountResult, r.AfterMount = -int(syscall.EPERM), nil
		r.BeforeUnpause = &pending{Returned: true, Result: result(syscall.EPERM)}
		r.ReclaimerLines = append(r.ReclaimerLines, "-1 client.4225 mds.0 rejected us (duplicated session uuid)")
	}
	for name, c := range map[string]struct {
		change                   func(*reclaim)
		refused, waited, mounted bool
	}{
		"it waited and succeeded": {func(*reclaim) {}, false, true, true},
		"it was refused":          {refused, true, false, false},
		"it was refused, but the client did not log it": {func(r *reclaim) {
			refused(r)
			r.ReclaimerLines = r.ReclaimerLines[:1]
		}, false, false, false},
		"it timed out during the pause": {func(r *reclaim) {
			refused(r)
			r.MountResult, r.BeforeUnpause.Result = -int(syscall.ETIMEDOUT), result(syscall.ETIMEDOUT)
		}, false, false, false},
		"it succeeded during the pause": {func(r *reclaim) {
			r.BeforeUnpause.Returned, r.BeforeUnpause.Result = true, result(0)
		}, false, false, true},
		"it failed after the pause": {func(r *reclaim) { r.MountResult = -int(syscall.EPERM) }, false, true, false},
		"the session did not close any more": {func(r *reclaim) {
			r.BeforeUnpause.Sessions[0].State = "opening"
		}, false, false, true},
		"the new session has no UUID": {func(r *reclaim) { r.AfterMount[0].UUID = "" }, false, true, false},
	} {
		r := pausedReclaim()
		c.change(&r)
		if r.refusedDuringPause() != c.refused || r.waitedDuringPause() != c.waited || r.mounted(uuid) != c.mounted {
			t.Errorf("%s: refused %t, waited %t, mounted %t", name, r.refusedDuringPause(), r.waitedDuringPause(), r.mounted(uuid))
		}
	}
}
