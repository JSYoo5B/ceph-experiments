package abort_during_complete_removes_tail_data

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/fault"
)

// dataPool has the head and the tail objects of the bucket. RGW keeps the state and the lock
// of an upload in another pool.
const dataPool = "default.rgw.buckets.data"

// separateData puts dataPool on one OSD and every other pool on the other one. It returns
// the first and keeps both up.
func separateData(lab *harness.Lab) *ceph.OSDContainer {
	lab.T.Helper()
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil || len(osds) != 2 {
		lab.T.Fatalf("got %d OSDs, want 2: %v", len(osds), err)
	}
	for i, class := range []string{"tc-data", "tc-other"} {
		name := fmt.Sprintf("osd.%d", osds[i].ID)
		lab.Exec("ceph", "osd", "crush", "rm-device-class", name)
		lab.Exec("ceph", "osd", "crush", "set-device-class", class, name)
		lab.Exec("ceph", "osd", "crush", "rule", "create-replicated", class, "default", "osd", class)
	}
	pools := strings.Fields(lab.Exec("ceph", "osd", "pool", "ls"))
	if !slices.Contains(pools, dataPool) {
		lab.T.Fatalf("condition not established: there is no pool %s", dataPool)
	}
	for _, pool := range pools {
		rule := "tc-other"
		if pool == dataPool {
			rule = "tc-data"
		}
		lab.Exec("ceph", "osd", "pool", "set", pool, "crush_rule", rule)
	}
	lab.WaitClean(lab.Site)
	lab.Exec("ceph", "osd", "set", "nodown")
	return osds[0]
}

// pauseOSD freezes an OSD and returns the function that lets it go on.
func pauseOSD(lab *harness.Lab, osd *ceph.OSDContainer) (resume func()) {
	lab.T.Helper()
	pause, err := fault.Pause(lab.Ctx, lab.Cluster, osd.Container)
	if err != nil {
		lab.T.Fatal(err)
	}
	return func() {
		lab.T.Helper()
		if err := pause.Resume(lab.Ctx); err != nil {
			lab.T.Fatal(err)
		}
	}
}

// collectGarbage deletes all objects that the garbage collection has, also those whose time
// has not come yet.
func collectGarbage(lab *harness.Lab) {
	lab.T.Helper()
	ctx, cancel := context.WithTimeout(lab.Ctx, 2*time.Minute)
	defer cancel()
	for left := []any{nil}; len(left) > 0; time.Sleep(time.Second) {
		if _, err := lab.Gateway.Admin(ctx, "gc", "process", "--include-all"); err != nil {
			lab.T.Fatalf("condition not established: %d entries left for the garbage collection: %v", len(left), err)
		}
		out, err := lab.Gateway.Admin(ctx, "gc", "list", "--include-all")
		if err != nil {
			lab.T.Fatalf("condition not established: the list of the garbage collection: %v", err)
		}
		left = harness.Decode[[]any](lab.T, string(out))
	}
}
