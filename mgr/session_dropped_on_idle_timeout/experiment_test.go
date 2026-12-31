package session_dropped_on_idle_timeout

import (
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type idleCase struct {
	osd string
	// idleSeconds is the time without received data after which the OSD closes a connection.
	idleSeconds string
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestIdleTimeout watches the session of an OSD with the manager while it sends reports all
// the time.
func TestIdleTimeout(t *testing.T) {
	// The cases share the cluster: each watches the session of an OSD of its own, and only
	// this OSD has the timeout of the case.
	lab := harness.Start(t)
	lab.Exec("ceph", "config", "set", "osd", "debug_mgrc", "20")
	lab.Exec("ceph", "config", "set", "osd", "debug_ms", "1")
	for name, c := range map[string]idleCase{
		"the default timeout of 15 minutes": {
			osd: "osd.1", idleSeconds: "900",
			reproducesOnAffected: false,
		},
		"a timeout of one minute": {
			osd: "osd.0", idleSeconds: "60",
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testIdleTimeout(lab.In(t), c) })
	}
}

func testIdleTimeout(lab *harness.Lab, c idleCase) {
	// Given an OSD that logs its reports and has the timeout. The option holds for new
	// connections, so the OSD starts again.
	lab.Exec("ceph", "config", "set", c.osd, "ms_connection_idle_timeout", c.idleSeconds)
	restartOSD(lab, c.osd)
	lab.WaitClean(lab.Site)
	requireOption(lab, c.osd, "ms_connection_idle_timeout", c.idleSeconds)

	// When it only sends reports, one per second, for five minutes. The cases do this at the
	// same time, after all OSDs have started again.
	lab.T.Parallel()
	manager := activeManager(lab)
	before := readSession(lab, c.osd, manager)
	time.Sleep(5 * time.Minute)
	got := readSession(lab, c.osd, manager).since(before)
	lab.T.Logf("%s: %+v", c.osd, got)
	requireActiveManager(lab, manager)
	requireReports(lab.T, got, 50)

	// Then the session is still the same. The defect is reproduced if the OSD has closed it as
	// idle again and again, and has started another one each time.
	if !c.reproducesOnAffected {
		requireOpen(lab.T, got)
		return
	}
	switch {
	case got.ClosedAsIdle >= 2 && got.Started == got.ClosedAsIdle:
		lab.Reproduced("the OSD closes its session with the manager as idle although it sends reports")
	case got.ClosedAsIdle == 0 && got.Started == 0:
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the sessions ended in another way: %+v", got)
	}
}
