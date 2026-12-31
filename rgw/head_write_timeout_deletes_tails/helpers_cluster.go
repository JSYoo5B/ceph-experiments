package head_write_timeout_deletes_tails

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/fault"
)

// headPool has the head objects, and dataPool, the pool of the storage class COLD, has
// the tail objects with the data.
const headPool, dataPool = "default.rgw.buckets.data", "tc-tails"

// separateHeadsFromData puts headPool on one OSD and every other pool on the other one.
// It returns the first and keeps both up.
func separateHeadsFromData(lab *harness.Lab) *ceph.OSDContainer {
	lab.T.Helper()
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil || len(osds) != 2 {
		lab.T.Fatalf("got %d OSDs, want 2: %v", len(osds), err)
	}
	for i, class := range []string{"tc-heads", "tc-other"} {
		name := fmt.Sprintf("osd.%d", osds[i].ID)
		lab.Exec("ceph", "osd", "crush", "rm-device-class", name)
		lab.Exec("ceph", "osd", "crush", "set-device-class", class, name)
		lab.Exec("ceph", "osd", "crush", "rule", "create-replicated", class, "default", "osd", class)
	}
	for _, pool := range strings.Fields(lab.Exec("ceph", "osd", "pool", "ls")) {
		rule := "tc-other"
		if pool == headPool {
			rule = "tc-heads"
		}
		lab.Exec("ceph", "osd", "pool", "set", pool, "crush_rule", rule)
	}
	lab.WaitClean(lab.Site)
	lab.Exec("ceph", "osd", "set", "noout")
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

// waitObjects waits until the pool has as many objects whose names end with suffix as it
// should have. If want is 0, it only needs objects that belong to other names.
func waitObjects(lab *harness.Lab, pool, suffix string, want int) {
	lab.T.Helper()
	names, err := harness.Poll(lab.Ctx, time.Minute, 30*time.Second, time.Second, func(ctx context.Context) ([]string, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.Client, "rados", "--pool", pool, "ls")
		if err != nil || code != 0 {
			// The timeout also applies to rados, and an OSD needs a moment after a pause.
			return []string{string(out)}, false, err
		}
		all := strings.Fields(string(out))
		matching := 0
		for _, name := range all {
			if strings.HasSuffix(name, suffix) {
				matching++
			}
		}
		return all, matching == want && len(all) > 0, nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: %d objects with %q in %s: %q: %v", want, suffix, pool, names.Value, err)
	}
}
