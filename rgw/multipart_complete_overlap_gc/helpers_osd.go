package multipart_complete_overlap_gc

import (
	"fmt"
	"strings"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/fault"
)

const indexPool = "default.rgw.buckets.index"

// separateIndex puts the pool of the bucket index on one OSD and every other pool on the
// other one. It returns the first and keeps both up.
func separateIndex(lab *harness.Lab) *ceph.OSDContainer {
	lab.T.Helper()
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil || len(osds) != 2 {
		lab.T.Fatalf("got %d OSDs, want 2: %v", len(osds), err)
	}
	for i, class := range []string{"tc-index", "tc-other"} {
		name := fmt.Sprintf("osd.%d", osds[i].ID)
		lab.Exec("ceph", "osd", "crush", "rm-device-class", name)
		lab.Exec("ceph", "osd", "crush", "set-device-class", class, name)
		lab.Exec("ceph", "osd", "crush", "rule", "create-replicated", class, "default", "osd", class)
	}
	found := false
	for _, pool := range strings.Fields(lab.Exec("ceph", "osd", "pool", "ls")) {
		rule := "tc-other"
		if pool == indexPool {
			rule, found = "tc-index", true
		}
		lab.Exec("ceph", "osd", "pool", "set", pool, "crush_rule", rule)
	}
	if !found {
		lab.T.Fatalf("condition not established: there is no pool %s", indexPool)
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
