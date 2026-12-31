package reclaim_closing_open

import (
	_ "embed"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// reclaimProgram uses the C interface of libcephfs, because the Python binding cannot
// reclaim a session or set a UUID.
//
//go:embed reclaim_and_mount.py
var reclaimProgram string

// session is one entry in the list of sessions of the MDS.
type session struct {
	ID    uint64 `json:"id"`
	State string `json:"state"`
	UUID  string `json:"uuid"`
}

type sessions []session

// has reports whether the client has a session in this state with this UUID.
func (s sessions) has(id uint64, state, uuid string) bool {
	return slices.Contains(s, session{id, state, uuid})
}

func (s sessions) hasClient(id uint64) bool {
	return slices.ContainsFunc(s, func(s session) bool { return s.ID == id })
}

// reclaim is what the program saw. The sessions are those of the MDS after a step.
type reclaim struct {
	Target         uint64   `json:"target"`
	Reclaimer      uint64   `json:"reclaimer"`
	AfterTarget    sessions `json:"after_target"`
	AfterReset     sessions `json:"after_reset"`
	OSDFlags       []string `json:"osd_flags"`
	AfterAdoption  sessions `json:"after_adoption"`
	AdoptionTook   float64  `json:"adoption_took"`
	BeforeUnpause  *pending `json:"before_unpause"`
	MountResult    int      `json:"mount_result"`
	AfterMount     sessions `json:"after_mount"`
	ReclaimerLines []string `json:"reclaimer_log"`
}

// pending is the state of the mount at the end of the pause.
type pending struct {
	Returned bool     `json:"returned"`
	Result   *int     `json:"result"`
	Sessions sessions `json:"sessions"`
}

func (r reclaim) clientLogged(text string) bool {
	return slices.ContainsFunc(r.ReclaimerLines, func(line string) bool { return strings.Contains(line, text) })
}

// refusedDuringPause reports whether the mount returned EPERM while the OSDs were paused,
// and the client has logged the refusal of the MDS.
func (r reclaim) refusedDuringPause() bool {
	eperm := -int(syscall.EPERM)
	p := r.BeforeUnpause
	return p != nil && p.Returned && p.Result != nil && *p.Result == eperm && r.MountResult == eperm &&
		r.clientLogged("rejected us (duplicated session uuid)")
}

// waitedDuringPause reports whether the mount still waited for the closing session when the
// pause ended.
func (r reclaim) waitedDuringPause() bool {
	p := r.BeforeUnpause
	return p != nil && !p.Returned && p.Sessions.has(r.Reclaimer, "closing", "")
}

// mounted reports whether the mount succeeded with a session that has the UUID.
func (r reclaim) mounted(uuid string) bool {
	return r.MountResult == 0 && r.AfterMount.has(r.Reclaimer, "open", uuid)
}

func reclaimAndMount(lab *harness.Lab, uuid string, pauseOSDs bool, shutdownTimeout, pause time.Duration) reclaim {
	lab.T.Helper()
	var got reclaim
	limits := harness.PythonLimits{Timeout: 8 * time.Minute, MaxStdout: 1 << 20, MaxStderr: 64 << 10}
	raw, err := lab.RunPythonLimited(lab.Ctx, limits, &got, reclaimProgram, lab.FS.FilesystemName, uuid,
		strconv.FormatBool(pauseOSDs), fmt.Sprint(shutdownTimeout.Seconds()), fmt.Sprint(pause.Seconds()))
	if err != nil {
		lab.T.Fatalf("%v: %.2048s", err, raw)
	}
	lab.T.Logf("%s", raw)
	return got
}

func requireReclaimed(t *testing.T, r reclaim, uuid string) {
	t.Helper()
	if err := checkReclaimed(r, uuid); err != nil {
		t.Fatalf("condition not established: %v", err)
	}
}

// checkReclaimed returns an error unless the reset ended the session of the target, which
// had the UUID, and left the reclaimer with an open session without one.
func checkReclaimed(r reclaim, uuid string) error {
	switch {
	case r.Target == 0 || r.Reclaimer == 0 || r.Target == r.Reclaimer:
		return fmt.Errorf("the target is client %d and the reclaimer client %d", r.Target, r.Reclaimer)
	case !r.AfterTarget.has(r.Target, "open", uuid):
		return fmt.Errorf("the target has no open session with the UUID: %+v", r.AfterTarget)
	case r.AfterReset.hasClient(r.Target) || !r.AfterReset.has(r.Reclaimer, "open", ""):
		return fmt.Errorf("after the reset the target still has a session, or the reclaimer has no open one without a UUID: %+v", r.AfterReset)
	}
	return nil
}

func requireStillClosing(t *testing.T, r reclaim, shutdownTimeout time.Duration) {
	t.Helper()
	if err := checkStillClosing(r, shutdownTimeout); err != nil {
		t.Fatalf("condition not established: %v", err)
	}
}

// checkStillClosing returns an error unless the OSDs were paused, the client gave up its
// wait for the close, and the MDS still had the session as closing.
func checkStillClosing(r reclaim, shutdownTimeout time.Duration) error {
	switch {
	case !slices.Contains(r.OSDFlags, "pauserd") || !slices.Contains(r.OSDFlags, "pausewr"):
		return fmt.Errorf("the OSDs have the flags %v", r.OSDFlags)
	case r.AdoptionTook < shutdownTimeout.Seconds()-1 || !r.clientLogged("did not respond to session close -- timing out"):
		return fmt.Errorf("the client got an answer to the close or did not wait for it (%.3f s)", r.AdoptionTook)
	case !r.AfterAdoption.has(r.Reclaimer, "closing", ""):
		return fmt.Errorf("the MDS does not have the session as closing: %+v", r.AfterAdoption)
	}
	return nil
}

func requireClosedAtOnce(t *testing.T, r reclaim, shutdownTimeout time.Duration) {
	t.Helper()
	if len(r.OSDFlags) > 0 || r.BeforeUnpause != nil || r.AdoptionTook >= shutdownTimeout.Seconds()-1 || r.clientLogged("did not respond to session close") {
		t.Fatalf("control not established: the OSDs were paused, or the client got no answer to the close (%.3f s)", r.AdoptionTook)
	}
}

func requireMounted(t *testing.T, r reclaim, uuid string) {
	t.Helper()
	if !r.mounted(uuid) {
		t.Fatalf("control not established: the mount returned %d, and the sessions are %+v", r.MountResult, r.AfterMount)
	}
}
