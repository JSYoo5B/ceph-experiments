package mirror_unlink_trashed_snapshot

import (
	"context"
	"errors"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// logUnlinks sets the log levels that readUnlink needs. The receiver already runs and gets
// them from the monitors, which must happen before it unlinks itself from the snapshot. If the
// lines are missing, the test fails.
//
// The receiver logs from which snapshot it unlinks itself. The request to the source runs in
// the receiver too, as the client of the peer, and logs the state of the snapshot.
func logUnlinks(lab *harness.Lab) {
	lab.T.Helper()
	lab.ExecIn(lab.RBDMirror.Destination.Client, "ceph", "config", "set", "client", "debug_rbd_mirror", "10")
	lab.ExecIn(lab.RBDMirror.Source.Client, "ceph", "config", "set", "client.rbd-mirror-peer", "debug_rbd", "15")
}

// waitForUnlink waits until the log of the receiver has the outcome of its unlink from the
// snapshot.
func waitForUnlink(lab *harness.Lab, s snapshot) {
	lab.T.Helper()
	last, err := harness.Poll(lab.Ctx, 4*time.Minute, 30*time.Second, 2*time.Second, func(ctx context.Context) (unlink, bool, error) {
		log, err := receiverLog(ctx, lab)
		if err != nil {
			return unlink{}, false, nil
		}
		u := parseUnlink(log, s.ID)
		if u.contradictory() {
			return u, false, errors.New("the outcome is neither a refusal nor a skip")
		}
		return u, u.refused() || u.skipped(), nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the unlink from the snapshot %d: %v; last %+v", s.ID, err, last.Value)
	}
	status, err := lab.RBDMirror.Forward.ImageStatus(lab.Ctx, imageName)
	lab.T.Logf("the unlink after %s: %+v; state of the image %s %q, %v", last.Elapsed.Round(time.Second), last.Value, status.State, status.Description, err)
}

// readUnlink reads the whole log of the receiver.
func readUnlink(lab *harness.Lab, s snapshot) unlink {
	lab.T.Helper()
	ctx, cancel := context.WithTimeout(lab.Ctx, 30*time.Second)
	defer cancel()
	log, err := receiverLog(ctx, lab)
	if err != nil {
		lab.T.Fatalf("read the log of the receiver: %v", err)
	}
	return parseUnlink(log, s.ID)
}

func receiverLog(ctx context.Context, lab *harness.Lab) (string, error) {
	logs, err := lab.RBDMirror.Forward.Daemons()[0].Logs(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = logs.Close() }()
	data, err := io.ReadAll(logs)
	return string(data), err
}

// The lines of the receiver about an unlink. An affected request refuses a snapshot in the
// trash, because it is not a mirror snapshot. A fixed one skips it like a missing one.
var (
	startedLine = regexp.MustCompile(`image_replayer::snapshot::Replayer: \S+ unlink_peer: remote_snap_id=(\d+)\s*$`)
	failedLine  = regexp.MustCompile(`image_replayer::snapshot::Replayer: \S+ handle_unlink_peer: failed to unlink local peer from remote image: \((\d+)\) `)
	refusedLine = regexp.MustCompile(`librbd::mirror::snapshot::UnlinkPeerRequest: \S+ unlink_peer: not mirror snapshot \(snap_id=(\d+)\)\s*$`)
	skippedLine = regexp.MustCompile(`librbd::mirror::snapshot::UnlinkPeerRequest: \S+ unlink_peer: missing or trashed snapshot: snap_id=(\d+)\s*$`)
	missingLine = regexp.MustCompile(`librbd::mirror::snapshot::UnlinkPeerRequest: \S+ unlink_peer: missing snapshot: snap_id=(\d+)\s*$`)
)

const einval = "22"

// unlink is what the log of the receiver has about its unlink from one snapshot.
type unlink struct {
	Started, Refused, Skipped, Missing bool
	// Errors are the error numbers of failed unlinks after the one from the snapshot and
	// before the next one.
	Errors []string
	// Lines are the lines of the log that say so.
	Lines []string
}

// refused tells whether the request refused the snapshot and the receiver then failed with
// EINVAL.
func (u unlink) refused() bool {
	return u.Started && u.Refused && len(u.Errors) > 0 && !u.contradictory()
}

// skipped tells whether the request skipped the snapshot and the receiver did not fail.
func (u unlink) skipped() bool { return u.Started && u.Skipped && !u.contradictory() }

// contradictory tells whether the log has something that belongs to neither outcome: a
// snapshot that is gone instead of in the trash, both outcomes, or another failure.
func (u unlink) contradictory() bool {
	otherError := slices.ContainsFunc(u.Errors, func(e string) bool { return e != einval })
	return u.Missing || u.Refused && u.Skipped || otherError || len(u.Errors) > 0 && !u.Refused
}

// parseUnlink collects the lines about the unlink from the snapshot.
//
// The receiver runs one unlink at a time, and the line about a failure names no snapshot. So a
// failure counts only between the unlink from the snapshot and the next one. These two lines
// keep their order. The lines of the request come from another thread, so they can be anywhere.
func parseUnlink(log string, snapshot uint64) unlink {
	var u unlink
	id := strconv.FormatUint(snapshot, 10)
	current := false
	for line := range strings.Lines(log) {
		line = strings.TrimRight(line, "\r\n")
		about := func(pattern *regexp.Regexp) bool {
			m := pattern.FindStringSubmatch(line)
			return m != nil && m[1] == id
		}
		switch {
		case startedLine.MatchString(line):
			current = about(startedLine)
			if !current {
				continue
			}
			u.Started = true
		case about(refusedLine):
			u.Refused = true
		case about(skippedLine):
			u.Skipped = true
		case about(missingLine):
			u.Missing = true
		case current && failedLine.MatchString(line):
			u.Errors = append(u.Errors, failedLine.FindStringSubmatch(line)[1])
		default:
			continue
		}
		u.Lines = append(u.Lines, line)
	}
	return u
}
