package force_promote_user_snap_crash

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// onSource runs rbd on the source with the identity of the mirror.
func onSource(lab *harness.Lab, args ...string) {
	lab.T.Helper()
	if _, err := lab.RBDMirror.Forward.SourceRBD(lab.Ctx, args...); err != nil {
		lab.T.Fatal(err)
	}
}

func stopReceiver(lab *harness.Lab) {
	lab.T.Helper()
	timeout := 10 * time.Second
	if err := lab.RBDMirror.Forward.Daemons()[0].Stop(lab.Ctx, &timeout); err != nil {
		lab.T.Fatal(err)
	}
}

// stopReads makes the pool of the source wait for a second replica, which cannot
// exist on one OSD.
func stopReads(lab *harness.Lab, pool string) {
	lab.T.Helper()
	source := lab.RBDMirror.Source.Client
	lab.ExecIn(source, "ceph", "osd", "pool", "set", pool, "size", "2")
	lab.ExecIn(source, "ceph", "osd", "pool", "set", pool, "min_size", "2")
	states, err := harness.Poll(lab.Ctx, time.Minute, 30*time.Second, time.Second, func(context.Context) ([]string, bool, error) {
		listing := harness.Decode[struct {
			PGs []struct{ State string } `json:"pg_stats"`
		}](lab.T, lab.ExecIn(source, "ceph", "pg", "ls-by-pool", pool, "--format", "json"))
		var states []string
		active := false
		for _, pg := range listing.PGs {
			states = append(states, pg.State)
			active = active || strings.Contains(pg.State, "active")
		}
		return states, len(states) > 0 && !active, nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the data pool of the source: %q: %v", states.Value, err)
	}
}

// snapshot is an entry of rbd snap ls.
type snapshot struct {
	Name      string
	Namespace struct {
		Type, State string
		Complete    *bool
	}
}

// copied tells whether the last snapshot is a complete mirror snapshot.
func copied(snapshots []snapshot) bool {
	if len(snapshots) == 0 {
		return false
	}
	last := snapshots[len(snapshots)-1].Namespace
	return last.Type == "mirror" && last.State == "non-primary" && last.Complete != nil && *last.Complete
}

// incomplete tells whether the last snapshot is an incomplete mirror snapshot, and
// whether there is a snapshot of the user before it exactly if there should be one.
func incomplete(snapshots []snapshot, withUser bool) bool {
	if len(snapshots) == 0 {
		return false
	}
	last := snapshots[len(snapshots)-1].Namespace
	return last.Type == "mirror" && last.State == "non-primary" && last.Complete != nil && !*last.Complete &&
		withUser == slices.ContainsFunc(snapshots, func(s snapshot) bool { return s.Name == userSnapshot })
}

// waitIncomplete waits until the last snapshot of the copy is an incomplete mirror
// snapshot, and requires a snapshot of the user before it if the image has one.
func waitIncomplete(lab *harness.Lab, image string, withUser bool) {
	lab.T.Helper()
	waitSnapshots(lab, image, func(snapshots []snapshot) bool { return incomplete(snapshots, withUser) })
}

// waitSnapshots waits until the snapshots of the copy of an image are as they should be.
func waitSnapshots(lab *harness.Lab, image string, ready func([]snapshot) bool) {
	lab.T.Helper()
	last, err := harness.Poll(lab.Ctx, 2*time.Minute, 30*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.RBDMirror.Destination.Client, "rbd", "snap", "ls", "--all", "--format", "json", image)
		if err != nil || code != 0 {
			return string(out), false, err
		}
		return string(out), ready(harness.Decode[[]snapshot](lab.T, string(out))), nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the snapshots of the copy of %s: %s: %v", image, last.Value, err)
	}
	lab.T.Logf("copy of %s: %s", image, last.Value)
}
