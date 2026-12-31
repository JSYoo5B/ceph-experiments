package mirror_unlink_trashed_snapshot

import (
	"strings"
	"testing"
)

// Lines in the form of the log of the receiver.
const (
	logStart   = "debug 2026-11-15T04:20:01.000+0000 7f00 10 rbd::mirror::image_replayer::snapshot::Replayer: 0x5600 unlink_peer: remote_snap_id=5"
	logRefused = "debug 2026-11-15T04:20:01.010+0000 7f01 -1 librbd::mirror::snapshot::UnlinkPeerRequest: 0x5700 unlink_peer: not mirror snapshot (snap_id=5)"
	logSkipped = "debug 2026-11-15T04:20:01.010+0000 7f01 15 librbd::mirror::snapshot::UnlinkPeerRequest: 0x5700 unlink_peer: missing or trashed snapshot: snap_id=5"
	logMissing = "debug 2026-11-15T04:20:01.010+0000 7f01 15 librbd::mirror::snapshot::UnlinkPeerRequest: 0x5700 unlink_peer: missing snapshot: snap_id=5"
	logInvalid = "debug 2026-11-15T04:20:01.020+0000 7f00 -1 rbd::mirror::image_replayer::snapshot::Replayer: 0x5600 handle_unlink_peer: failed to unlink local peer from remote image: (22) Invalid argument"
	logTimeout = "debug 2026-11-15T04:20:01.020+0000 7f00 -1 rbd::mirror::image_replayer::snapshot::Replayer: 0x5600 handle_unlink_peer: failed to unlink local peer from remote image: (110) Connection timed out"
)

func TestParseUnlink(t *testing.T) {
	// The same lines about other snapshots do not count.
	other := []string{
		strings.ReplaceAll(logStart, "=5", "=15"),
		strings.ReplaceAll(logRefused, "=5)", "=15)"),
		strings.ReplaceAll(logSkipped, "=5", "=51"),
		strings.ReplaceAll(logMissing, "=5", "=4"),
	}
	for name, c := range map[string]struct {
		log                             []string
		refused, skipped, contradictory bool
	}{
		"refused and failed":                  {log: []string{logStart, logRefused, logInvalid}, refused: true},
		"skipped":                             {log: []string{logStart, logSkipped}, skipped: true},
		"refused, not failed yet":             {log: []string{logStart, logRefused}},
		"started only":                        {log: []string{logStart}},
		"nothing about the snapshot":          {log: other},
		"a failure before the start":          {log: []string{logInvalid, logStart}},
		"the snapshot is gone":                {log: []string{logStart, logMissing}, contradictory: true},
		"refused and skipped":                 {log: []string{logStart, logRefused, logSkipped}, contradictory: true},
		"refused before the start is logged":  {log: []string{logRefused, logStart, logInvalid}, refused: true},
		"refused without a start":             {log: []string{logRefused}},
		"a failure of the next unlink":        {log: []string{logStart, logRefused, other[0], logInvalid}},
		"a failure without a start":           {log: []string{logRefused, logInvalid}},
		"skipped, but failed":                 {log: []string{logStart, logSkipped, logInvalid}, contradictory: true},
		"refused, but failed otherwise":       {log: []string{logStart, logRefused, logTimeout}, contradictory: true},
		"failed otherwise without a refusal":  {log: []string{logStart, logTimeout}, contradictory: true},
		"skipped, and the next unlink failed": {log: []string{logStart, logSkipped, other[0], logInvalid}, skipped: true},
		"refused, and another unlink follows": {log: []string{logStart, logRefused, logInvalid, other[0]}, refused: true},
	} {
		for _, end := range []string{"\n", "\r\n"} {
			u := parseUnlink(strings.Join(c.log, end)+end, 5)
			if u.refused() != c.refused || u.skipped() != c.skipped || u.contradictory() != c.contradictory {
				t.Errorf("%s: refused %t, skipped %t, contradictory %t: %+v", name, u.refused(), u.skipped(), u.contradictory(), u)
			}
		}
	}
}
