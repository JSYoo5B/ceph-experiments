package kill_only_session_during_create

import (
	_ "embed"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// evictProgram has the libcephfs clients in one process, one of which waits in a thread.
//
//go:embed evict_client_during_create.py
var evictProgram string

// eviction is what the program saw. Waited reports whether the create waited for the
// journal, and Killing whether the MDS had the session in this state before the journal
// went on. Ended reports whether the MDS answered that the session has ended.
type eviction struct {
	Sessions int  `json:"sessions"`
	Waited   bool `json:"waited"`
	Killing  bool `json:"killing"`
	Ended    bool `json:"ended"`
}

// daemon is what the MDS showed. Crash is the failed assertion that ended it, if any.
type daemon struct {
	Running bool
	Crash   string
}

func evictFirstClient(lab *harness.Lab, clients int, create bool) eviction {
	lab.T.Helper()
	got := harness.Decode[eviction](lab.T, lab.Python(evictProgram, lab.FS.FilesystemName, fmt.Sprint(clients), strconv.FormatBool(create)))
	lab.T.Logf("%+v", got)
	return got
}

func requireSessions(t *testing.T, e eviction, want int) {
	t.Helper()
	if e.Sessions != want {
		t.Fatalf("condition not established: the MDS had %d sessions, want %d", e.Sessions, want)
	}
}

func requireKilledDuringCreate(t *testing.T, e eviction) {
	t.Helper()
	if !e.Waited || !e.Killing {
		t.Fatalf("condition not established: the session was not killed while the create waited: %+v", e)
	}
}

func requireEnded(t *testing.T, e eviction) {
	t.Helper()
	if !e.Ended {
		t.Fatalf("control not established: the MDS did not end the session: %+v", e)
	}
}

func requireRunning(t *testing.T, d daemon) {
	t.Helper()
	if d != (daemon{Running: true}) {
		t.Fatalf("control not established: the MDS does not run any more: %+v", d)
	}
}

// readMDS reads the state and the log of the MDS. ceph-mds is the first process of its
// container, so the container stops with it.
func readMDS(lab *harness.Lab) daemon {
	lab.T.Helper()
	// An aborting MDS can need a moment to end after its report.
	time.Sleep(5 * time.Second)
	mdss := lab.FS.MDSs()
	if len(mdss) != 1 {
		lab.T.Fatalf("got %d MDSs, want 1", len(mdss))
	}
	state, err := mdss[0].State(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	logs, err := mdss[0].Logs(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	log, err := io.ReadAll(logs)
	if err := errors.Join(err, logs.Close()); err != nil {
		lab.T.Fatal(err)
	}
	d := daemon{Running: state.Running, Crash: failedAssertion(string(log))}
	lab.T.Logf("MDS: %+v", d)
	return d
}

// failedAssertion returns the failed assertion that ended a daemon. It is empty if log does
// not end in an abort.
func failedAssertion(log string) string {
	_, after, found := strings.Cut(log, "FAILED ceph_assert(")
	if !found || !strings.Contains(after, "*** Caught signal (Aborted) **") {
		return ""
	}
	condition, _, _ := strings.Cut(after, "\n")
	return strings.TrimSuffix(strings.TrimSpace(condition), ")")
}
