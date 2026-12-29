package force_promote_user_snap_crash_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

//go:embed contents.py
var contentsProgram string

const (
	dataPool = "tc-data"
	size     = 4 << 20
	// The second image has a snapshot of the user.
	plain, user  = "tc-rbd/plain", "tc-rbd/user"
	userSnapshot = "tc-user"
)

// TestForcedPromotion reports whether rbd crashes at a snapshot of the user when it looks
// for the mirror snapshot to roll back to.
func TestForcedPromotion(t *testing.T) {
	// Given two images whose last mirror snapshot is only partly copied. One of them has
	// a snapshot of the user before it. The copy cannot go on.
	lab := harness.Start(t)
	first, second := harness.RBDPayload(size, 1), harness.RBDPayload(size, 2)
	for _, image := range []string{plain, user} {
		lab.ExecIn(lab.RBDMirror.Source.Client, "rbd", "create", image, "--size", "4M", "--data-pool", dataPool, "--image-feature", "layering,exclusive-lock")
		sourceRBD(t, lab, "mirror", "image", "enable", image, "snapshot")
	}
	for _, image := range []string{plain, user} {
		waitCopy(t, lab, image, make([]byte, size))
		waitSnapshots(t, lab, image, copied)
		harness.RBDWriteRange(t, lab.Ctx, lab.RBDMirror.Source.Client, image, size, 0, first)
		sourceRBD(t, lab, "mirror", "image", "snapshot", image)
	}
	for _, image := range []string{plain, user} {
		waitCopy(t, lab, image, first)
	}
	sourceRBD(t, lab, "snap", "create", "--no-progress", user+"@"+userSnapshot)
	for _, image := range []string{plain, user} {
		harness.RBDWriteRange(t, lab.Ctx, lab.RBDMirror.Source.Client, image, size, 0, second)
	}
	stopReads(t, lab)
	for _, image := range []string{plain, user} {
		sourceRBD(t, lab, "mirror", "image", "snapshot", image)
	}
	waitPartialCopy(t, lab, plain, false)
	waitPartialCopy(t, lab, user, true)
	timeout := 10 * time.Second
	if err := lab.RBDMirror.Forward.Daemons()[0].Stop(lab.Ctx, &timeout); err != nil {
		t.Fatal(err)
	}
	waitPartialCopy(t, lab, plain, false)
	waitPartialCopy(t, lab, user, true)
	if p := promote(t, lab, plain); p != promoted {
		t.Fatalf("control not established: the image without a snapshot of the user: %+v", p)
	}

	// When the image with the snapshot of the user is promoted.
	p := promote(t, lab, user)

	// Then rbd crashes on an affected version, and the image is primary on a fixed one.
	lab.Report(judge(p))
}

// sourceRBD runs rbd on the source with the identity of the mirror.
func sourceRBD(t *testing.T, lab *harness.Lab, args ...string) {
	t.Helper()
	if _, err := lab.RBDMirror.Forward.SourceRBD(lab.Ctx, args...); err != nil {
		t.Fatal(err)
	}
}

// waitCopy waits until the copy of an image has the data.
func waitCopy(t *testing.T, lab *harness.Lab, image string, want []byte) {
	t.Helper()
	if _, err := harness.Poll(lab.Ctx, 4*time.Minute, time.Minute, 2*time.Second, func(ctx context.Context) (struct{}, bool, error) {
		data, err := harness.RBDExport(ctx, lab.RBDMirror.Destination.Client, image)
		return struct{}{}, err == nil && bytes.Equal(data, want), nil
	}); err != nil {
		t.Fatalf("condition not established: the copy of %s: %v", image, err)
	}
}

// stopReads makes the data pool of the source wait for a second replica, which cannot
// exist on one OSD.
func stopReads(t *testing.T, lab *harness.Lab) {
	t.Helper()
	source := lab.RBDMirror.Source.Client
	lab.ExecIn(source, "ceph", "osd", "pool", "set", dataPool, "size", "2")
	lab.ExecIn(source, "ceph", "osd", "pool", "set", dataPool, "min_size", "2")
	states, err := harness.Poll(lab.Ctx, time.Minute, 30*time.Second, time.Second, func(context.Context) ([]string, bool, error) {
		listing := harness.Decode[struct {
			PGs []struct{ State string } `json:"pg_stats"`
		}](t, lab.ExecIn(source, "ceph", "pg", "ls-by-pool", dataPool, "--format", "json"))
		var states []string
		active := false
		for _, pg := range listing.PGs {
			states = append(states, pg.State)
			active = active || strings.Contains(pg.State, "active")
		}
		return states, len(states) > 0 && !active, nil
	})
	if err != nil {
		t.Fatalf("condition not established: the data pool of the source: %q: %v", states.Value, err)
	}
}

// waitPartialCopy waits until the last snapshot of the copy is an incomplete mirror
// snapshot, and requires a snapshot of the user before it if the image has one.
func waitPartialCopy(t *testing.T, lab *harness.Lab, image string, withUser bool) {
	t.Helper()
	waitSnapshots(t, lab, image, func(snapshots []snapshot) bool { return partlyCopied(snapshots, withUser) })
}

// waitSnapshots waits until the snapshots of the copy of an image are as they should be.
func waitSnapshots(t *testing.T, lab *harness.Lab, image string, ready func([]snapshot) bool) {
	t.Helper()
	last, err := harness.Poll(lab.Ctx, 2*time.Minute, 30*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.RBDMirror.Destination.Client, "rbd", "snap", "ls", "--all", "--format", "json", image)
		if err != nil || code != 0 {
			return string(out), false, err
		}
		return string(out), ready(harness.Decode[[]snapshot](t, string(out))), nil
	})
	if err != nil {
		t.Fatalf("condition not established: the snapshots of the copy of %s: %s: %v", image, last.Value, err)
	}
	t.Logf("copy of %s: %s", image, last.Value)
}

// promote promotes a copy by force and compares it with its last complete mirror snapshot.
// The two must differ before, so that the rollback has something to do.
func promote(t *testing.T, lab *harness.Lab, image string) promotion {
	t.Helper()
	client := lab.RBDMirror.Destination.Client
	pool, name, _ := strings.Cut(image, "/")
	before := harness.Decode[struct{ Head, Snapshot string }](t, lab.ExecIn(client, "python3", "-c", contentsProgram, pool, name))
	zeros := fmt.Sprintf("%x", sha256.Sum256(make([]byte, size)))
	t.Logf("%s before the promotion: %+v, the snapshot is zero: %v", image, before, before.Snapshot == zeros)
	if before.Head == before.Snapshot {
		t.Fatalf("condition not established: %s is equal to its complete mirror snapshot", image)
	}
	ctx, cancel := context.WithTimeout(lab.Ctx, 3*time.Minute)
	defer cancel()
	code, out, err := harness.ExecCombined(ctx, client, "rbd", "mirror", "image", "promote", "--force", image)
	if err != nil {
		t.Fatalf("promote %s: %v: %s", image, err, out)
	}
	t.Logf("promote %s: exit status %d: %.1500s", image, code, out)
	info := harness.Decode[struct {
		Mirroring struct{ Primary bool }
	}](t, lab.ExecIn(client, "rbd", "info", "--format", "json", image))
	data, err := harness.RBDExport(lab.Ctx, client, image)
	if err != nil {
		t.Fatal(err)
	}
	return promotion{Exit: code, Primary: info.Mirroring.Primary, RolledBack: fmt.Sprintf("%x", sha256.Sum256(data)) == before.Snapshot}
}
