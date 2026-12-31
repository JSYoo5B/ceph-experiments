package session_dropped_on_idle_timeout

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

// session is what the log of an OSD shows about its session with the manager.
type session struct {
	// Reports is the number of reports that the OSD sent.
	Reports int
	// ClosedAsIdle is the number of connections to the manager that the OSD closed as idle.
	ClosedAsIdle int
	// Started is the number of sessions that it started.
	Started int
}

func (s session) since(before session) session {
	return session{s.Reports - before.Reports, s.ClosedAsIdle - before.ClosedAsIdle, s.Started - before.Started}
}

// parseSession counts the lines of the log of an OSD. manager is the address of the active
// manager in the lines about connections.
func parseSession(log, manager string) session {
	var s session
	for line := range strings.Lines(log) {
		switch {
		case strings.Contains(line, "mgrc") && strings.Contains(line, "encoded ") && strings.Contains(line, " bytes"):
			s.Reports++
		case strings.Contains(line, "mgrc") && strings.Contains(line, "Starting new session with"):
			s.Started++
		case strings.Contains(line, "tick idle (") && strings.Contains(line, ">> ") && strings.Contains(line, manager):
			s.ClosedAsIdle++
		}
	}
	return s
}

func readSession(lab *harness.Lab, osd, manager string) session {
	lab.T.Helper()
	logs, err := findOSD(lab, osd).Logs(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	log, err := io.ReadAll(logs)
	if err := errors.Join(err, logs.Close()); err != nil {
		lab.T.Fatal(err)
	}
	return parseSession(string(log), manager)
}

// activeManager returns the first address of the active manager, as the logs show it.
func activeManager(lab *harness.Lab) string {
	lab.T.Helper()
	m := harness.Decode[struct {
		Addresses struct {
			List []struct {
				Type    string `json:"type"`
				Address string `json:"addr"`
				Nonce   uint64 `json:"nonce"`
			} `json:"addrvec"`
		} `json:"active_addrs"`
	}](lab.T, lab.Exec("ceph", "mgr", "dump", "--format", "json"))
	if len(m.Addresses.List) == 0 {
		lab.T.Fatal("the active manager has no address")
	}
	a := m.Addresses.List[0]
	return fmt.Sprintf("%s:%s/%d", a.Type, a.Address, a.Nonce)
}

func findOSD(lab *harness.Lab, name string) *ceph.OSDContainer {
	lab.T.Helper()
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	for _, osd := range osds {
		if fmt.Sprintf("osd.%d", osd.ID) == name {
			return osd
		}
	}
	lab.T.Fatalf("there is no %s", name)
	return nil
}

func restartOSD(lab *harness.Lab, name string) {
	lab.T.Helper()
	osd, timeout := findOSD(lab, name), 20*time.Second
	if err := osd.Stop(lab.Ctx, &timeout); err != nil {
		lab.T.Fatal(err)
	}
	if err := osd.Start(lab.Ctx); err != nil {
		lab.T.Fatal(err)
	}
}

// requireOption requires that the running daemon has this value.
func requireOption(lab *harness.Lab, daemon, option, want string) {
	lab.T.Helper()
	if got := lab.Exec("ceph", "config", "show", daemon, option); got != want {
		lab.T.Fatalf("condition not established: %s of %s is %q, want %q", option, daemon, got, want)
	}
}

func requireActiveManager(lab *harness.Lab, want string) {
	lab.T.Helper()
	if got := activeManager(lab); got != want {
		lab.T.Fatalf("condition not established: the manager changed from %s to %s", want, got)
	}
}

// requireReports requires that the OSD has sent reports all the time. Even the default period
// of five seconds gives 60 in five minutes.
func requireReports(t *testing.T, s session, least int) {
	t.Helper()
	if s.Reports < least {
		t.Fatalf("condition not established: the OSD sent few reports: %+v", s)
	}
}

func requireOpen(t *testing.T, s session) {
	t.Helper()
	if s.ClosedAsIdle != 0 || s.Started != 0 {
		t.Fatalf("control not established: the OSD with the default timeout did not keep its session: %+v", s)
	}
}
