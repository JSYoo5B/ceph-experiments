package pool_created_in_degraded_stretch_mode

import (
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

const content = "content"

// pool is what a pool showed after the datacenter returned.
type pool struct {
	Size    int `json:"size"`
	MinSize int `json:"min_size"`
	// Readable tells whether its object can be read.
	Readable bool `json:"-"`
}

func createPool(lab *harness.Lab, name string) {
	lab.T.Helper()
	lab.Exec("ceph", "osd", "pool", "create", name, "8", "8", "replicated", "tc-stretch", "--autoscale-mode=off")
	lab.Exec("ceph", "osd", "pool", "application", "enable", name, "rados")
}

func writeObject(lab *harness.Lab, name string) {
	lab.T.Helper()
	lab.Exec("sh", "-ec", `printf %s "$1" | timeout 60 rados --pool "$0" put object -`, name, content)
}

// readPool reads the settings of the pool and its object. The read has a minute: it waits as
// long as the placement group is not active.
func readPool(lab *harness.Lab, name string) pool {
	lab.T.Helper()
	got := harness.Decode[pool](lab.T, lab.Exec("ceph", "osd", "pool", "get", name, "all", "--format", "json"))
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Client, "timeout", "60", "rados", "--pool", name, "get", "object", "-")
	switch {
	case err != nil:
		lab.T.Fatal(err)
	case code == 0 && string(out) == content:
		got.Readable = true
	case code != 124: // The exit code of timeout.
		lab.T.Fatalf("read the object of %s: exit code %d: %s", name, code, out)
	}
	lab.T.Logf("%s: %+v\n%s", name, got, lab.Exec("ceph", "pg", "ls-by-pool", name))
	return got
}

func requirePool(t *testing.T, got, want pool) {
	t.Helper()
	if got != want {
		t.Fatalf("control not established: the pool from before the failure is %+v, want %+v", got, want)
	}
}

// findDaemons returns the containers of the datacenter.
func findDaemons(lab *harness.Lab, dc datacenter) ([]*ceph.OSDContainer, *ceph.MonitorContainer) {
	lab.T.Helper()
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	osds = slices.DeleteFunc(osds, func(osd *ceph.OSDContainer) bool { return !slices.Contains(dc.OSDs, osd.ID) })
	mons, err := lab.Cluster.Monitors(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	mons = slices.DeleteFunc(mons, func(mon *ceph.MonitorContainer) bool { return mon.DaemonName != dc.Mon })
	if len(osds) != 2 || len(mons) != 1 {
		lab.T.Fatalf("got %d OSDs and %d monitors of %+v, want 2 and 1", len(osds), len(mons), dc)
	}
	return osds, mons[0]
}
