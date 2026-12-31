package lc_max_worker_above_ten_aborts

import (
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestLifecycleWorkers starts a gateway with more than ten lifecycle workers.
func TestLifecycleWorkers(t *testing.T) {
	// Given a gateway that starts with ten workers.
	lab := harness.Start(t)
	setWorkers(lab, "10")
	requireRunning(t, restartGateway(lab), "10")

	// When it starts with eleven.
	setWorkers(lab, "11")
	got := restartGateway(lab)

	// Then it runs with eleven. The defect is reproduced if it aborts, because the name of the
	// eleventh thread is too long.
	nameTooLong := strings.Contains(got.Assertion, "Thread::create") && strings.Contains(got.Assertion, "strlen(name)")
	switch {
	case !got.Running && nameTooLong:
		lab.Reproduced("radosgw aborted at its start")
	case got.runsWith("11"):
		lab.NotReproduced()
	default:
		t.Fatalf("the gateway neither aborted on the name of a thread nor runs with eleven workers: %+v", got)
	}
}
