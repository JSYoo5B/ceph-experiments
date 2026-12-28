package retained_snapshot_full_pool_test

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/cephfs/subvolume"
	"github.com/JSYoo5B/ceph-testcontainers-go/override"
	tcexec "github.com/testcontainers/testcontainers-go/exec"
)

// fullRatios are the thresholds that make the cluster's few written bytes
// exceed the full ratio.
var fullRatios = ceph.FullRatios{NearFull: .0001, BackfillFull: .0002, Full: .0003}

// fullnessChecks are the health checks that low thresholds raise.
var fullnessChecks = []string{"OSD_FULL", "OSD_BACKFILLFULL", "OSD_NEARFULL", "POOL_FULL", "POOL_NEARFULL", "POOL_BACKFILLFULL"}

// filesProgram writes a file or observes files, directories and the subvolume
// metadata. Each call mounts the filesystem with a libcephfs client of its own.
//
//go:embed files.py
var filesProgram string

// TestCephFSRetainedSnapshotRemovalOnAFullPool reports whether a subvolume
// removal with retained snapshots that fails on a full cluster leaves metadata
// that names a live directory that is gone.
func TestCephFSRetainedSnapshotRemovalOnAFullPool(t *testing.T) {
	// Given a subvolume whose snapshot holds one content and whose live file
	// holds another.
	lab := harness.Start(t)
	c := newRetainedCase(t, lab)

	// When "subvolume rm --retain-snapshots" fails to write its metadata
	// because the cluster is full, and the cluster then has space again.
	full := c.fillCluster(t)
	trigger := c.removeWhileFull(t)
	full.restore(t)

	// Then an affected version has already moved the live directory away and
	// can no longer open the subvolume. A fixed one changed nothing, and a
	// second removal retains the snapshot.
	symptoms, err := judgeRemoval(c.observeAndRetry(t, trigger))
	if err == nil && len(symptoms) == 0 {
		c.removeSnapshot(t)
	}
	// An inconsistent subvolume goes with the disposable cluster.
	lab.Report(symptoms, err)
}

// retainedCase is the subvolume with its paths before the removal.
type retainedCase struct {
	lab                    *harness.Lab
	observer               *ceph.Observer
	livePath, snapshotPath string
	// base is the directory of the subvolume, with its metadata file.
	base string
}

// newRetainedCase creates the subvolume and its snapshot and requires that the
// volumes interface, the metadata and the two files agree.
func newRetainedCase(t *testing.T, lab *harness.Lab) *retainedCase {
	t.Helper()
	observer, err := ceph.Observe(lab.Cluster)
	if err != nil {
		t.Fatal(err)
	}
	c := &retainedCase{lab: lab, observer: observer}
	volume, err := subvolume.Create(lab.Ctx, lab.FS, subvolume.Config{Name: retainedName})
	if err != nil {
		t.Fatal(err)
	}
	c.write(t, volume.Path+"/data", snapshotLabel)
	snapshot, err := volume.CreateSnapshot(lab.Ctx, retainedSnapshot)
	if err != nil {
		t.Fatal(err)
	}
	c.write(t, volume.Path+"/data", liveLabel)

	getPath, snapshotGetPath := c.getPath(t), c.snapshotGetPath(t)
	c.livePath, c.snapshotPath = strings.TrimSpace(getPath.Out), strings.TrimSpace(snapshotGetPath.Out)
	if !getPath.OK || !snapshotGetPath.OK || c.livePath != volume.Path || c.snapshotPath != snapshot.Path {
		t.Fatalf("control failed: getpath %s %q and snapshot getpath %s %q, want %s and %s", getPath, c.livePath, snapshotGetPath, c.snapshotPath, volume.Path, snapshot.Path)
	}
	c.base = path.Dir(c.livePath)
	before := c.observe(t, "before the removal")
	global := before.Meta.Sections["GLOBAL"]
	if before.Meta.Errno != 0 || global["version"] != "2" || global["type"] != "subvolume" || global["state"] != "complete" || global["path"] != c.livePath {
		t.Fatalf("condition not established: the subvolume is not a complete v2 subvolume at %s: %+v", c.livePath, before.Meta)
	}
	live, saved := before.Files["live"], before.Files["snapshot"]
	if !before.Dirs["base"].contains(c.livePath) || live.Errno != 0 || saved.Errno != 0 || live.SHA256 != retainedDigest(liveLabel) || saved.SHA256 != retainedDigest(snapshotLabel) {
		t.Fatalf("control failed: the live and snapshot files hold %s and %s, want %s and %s", live.SHA256, saved.SHA256, retainedDigest(liveLabel), retainedDigest(snapshotLabel))
	}
	return c
}

// fullCluster is a cluster that fullRatios make full.
type fullCluster struct {
	c        *retainedCase
	original ceph.FullRatioSnapshot
	handle   *override.FullRatiosHandle
}

// fillCluster lowers the full ratios and waits until every OSD refuses writes.
// The ratios are restored before the cluster goes away, also after a failure.
func (c *retainedCase) fillCluster(t *testing.T) *fullCluster {
	t.Helper()
	original, err := c.observer.FullRatios(c.lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := override.SetFullRatios(c.lab.Ctx, c.lab.Cluster, fullRatios)
	// A failed application may still own a partial override, and the
	// returned handle is never nil.
	t.Cleanup(func() {
		ctx, stop := context.WithTimeout(context.Background(), 2*time.Minute)
		defer stop()
		if err := handle.Restore(ctx); err != nil {
			t.Errorf("restore the full ratios: %v", err)
		}
	})
	if err != nil {
		t.Fatalf("condition not established: lower the full ratios: %v", err)
	}
	full := waitHealth(t, c.lab, c.observer, func(checks map[string]ceph.HealthCheck) bool { _, ok := checks["OSD_FULL"]; return ok })
	t.Logf("full: health %s with %v", full.Status, healthCodes(full))
	epoch := waitFullMap(t, c.lab)
	t.Logf("full: every pool is flagged full at osdmap epoch %d, and every OSD has that map", epoch)
	return &fullCluster{c, original, handle}
}

// restore gives the ratios back and waits until no fullness check is left.
func (f *fullCluster) restore(t *testing.T) {
	t.Helper()
	ctx := f.c.lab.Ctx
	if err := f.handle.Restore(ctx); err != nil {
		t.Fatalf("condition not established: restore the full ratios: %v", err)
	}
	restored, err := f.c.observer.FullRatios(ctx)
	if err != nil || restored.FSID != f.original.FSID || restored.Ratios != f.original.Ratios {
		t.Fatalf("condition not established: the full ratios read back as %+v (%v), want %+v", restored, err, f.original)
	}
	healthy := waitHealth(t, f.c.lab, f.c.observer, func(checks map[string]ceph.HealthCheck) bool {
		return !slices.ContainsFunc(fullnessChecks, func(code string) bool { _, ok := checks[code]; return ok })
	})
	t.Logf("restored: ratios %+v, health %s with %v", restored.Ratios, healthy.Status, healthCodes(healthy))
}

// removeWhileFull runs the removal once and requires that it fails because its
// metadata cannot be written.
func (c *retainedCase) removeWhileFull(t *testing.T) fullRemovalTrigger {
	t.Helper()
	removal, err := c.lab.Cluster.RunNativeCommand(c.lab.Ctx, c.lab.Client, ceph.NativeCommand{
		Argv:    []string{"ceph", "--connect-timeout", "5", "fs", "subvolume", "rm", c.lab.FS.FilesystemName, retainedName, "--retain-snapshots"},
		Timeout: 3 * time.Minute, MaxStdout: 16 << 10, MaxStderr: 16 << 10, Label: "CephFS full-pool retained snapshot removal",
	})
	t.Logf("removal on the full cluster: exit=%d error=%v stderr=%s", removal.ExitCode, err, removal.Stderr)
	if err != nil || !removal.Complete() {
		t.Fatalf("condition not established: unavailable observation of the removal: %v", err)
	}
	trigger := fullRemovalTrigger{exitCode: removal.ExitCode, stderr: string(removal.Stderr)}
	if removal.ExitCode == 0 {
		c.observe(t, "after a removal that succeeded")
	}
	if err := trigger.verify(); err != nil {
		t.Fatal(err)
	}
	return trigger
}

// observeAndRetry reads what the failed removal left, removes the subvolume
// again and reads what a successful retry left.
func (c *retainedCase) observeAndRetry(t *testing.T, trigger fullRemovalTrigger) removalReport {
	t.Helper()
	after := c.observe(t, "after the failed removal")
	report := removalReport{
		Trigger: trigger, LivePath: c.livePath, SnapshotPath: c.snapshotPath,
		LiveSHA: retainedDigest(liveLabel), SnapshotSHA: retainedDigest(snapshotLabel),
		Base: after.Dirs["base"], Meta: after.Meta, Live: after.Files["live"], Snapshot: after.Files["snapshot"],
	}
	report.GetPath, report.SnapshotGetPath, report.Info = c.getPath(t), c.snapshotGetPath(t), c.info(t)
	report.Retry = c.command(t, "rm", c.lab.FS.FilesystemName, retainedName, "--retain-snapshots")
	if report.Retry.OK {
		report.RetryInfo, report.RetryGetPath, report.RetrySnapshotGetPath = c.info(t), c.getPath(t), c.snapshotGetPath(t)
		if report.RetrySnapshotGetPath.OK {
			retained := c.observePaths(t, "after the retry", map[string]string{"snapshot": strings.TrimSpace(report.RetrySnapshotGetPath.Out) + "/data"}, map[string]string{})
			report.RetryMeta, report.RetrySnapshot = retained.Meta, retained.Files["snapshot"]
		}
	}
	t.Logf("volumes interface: getpath %s %q, snapshot getpath %s %q, info %s, retry %s, after the retry info %s output %q, getpath %s, snapshot getpath %s %q, snapshot file %+v",
		report.GetPath, strings.TrimSpace(report.GetPath.Out), report.SnapshotGetPath, strings.TrimSpace(report.SnapshotGetPath.Out), report.Info,
		report.Retry, report.RetryInfo, strings.TrimSpace(report.RetryInfo.Out), report.RetryGetPath, report.RetrySnapshotGetPath, strings.TrimSpace(report.RetrySnapshotGetPath.Out), report.RetrySnapshot)
	return report
}

// removeSnapshot removes the retained snapshot and requires that the subvolume
// goes with it.
func (c *retainedCase) removeSnapshot(t *testing.T) {
	t.Helper()
	if removed := c.command(t, "snapshot", "rm", c.lab.FS.FilesystemName, retainedName, retainedSnapshot); !removed.OK {
		t.Fatalf("remove the retained snapshot: %s", removed)
	}
	if names, err := subvolume.Names(c.lab.Ctx, c.lab.FS, ""); err != nil || slices.Contains(names, retainedName) {
		t.Fatalf("the retained subvolume is still listed: %v %v", names, err)
	}
}

// command runs "ceph fs subvolume" with args. An errno is an outcome, and every
// other failure ends the test.
func (c *retainedCase) command(t *testing.T, args ...string) cephOutcome {
	t.Helper()
	ctx, stop := context.WithTimeout(c.lab.Ctx, 3*time.Minute)
	defer stop()
	out, err := c.lab.Cluster.Ceph(ctx, append([]string{"fs", "subvolume"}, args...)...)
	var failure *ceph.NativeFailure
	switch {
	case err == nil:
		return cephOutcome{OK: true, Out: string(out)}
	case errors.As(err, &failure):
		return cephOutcome{Errno: failure.Errno, Reason: failure.Reason, Out: string(out)}
	default:
		t.Fatalf("fs subvolume %s: %v", args[0], err)
		return cephOutcome{}
	}
}

func (c *retainedCase) getPath(t *testing.T) cephOutcome {
	t.Helper()
	return c.command(t, "getpath", c.lab.FS.FilesystemName, retainedName)
}

func (c *retainedCase) snapshotGetPath(t *testing.T) cephOutcome {
	t.Helper()
	return c.command(t, "snapshot", "getpath", c.lab.FS.FilesystemName, retainedName, retainedSnapshot)
}

func (c *retainedCase) info(t *testing.T) cephOutcome {
	t.Helper()
	return c.command(t, "info", c.lab.FS.FilesystemName, retainedName)
}

// write replaces the content of file with the one of label.
func (c *retainedCase) write(t *testing.T, file, label string) {
	t.Helper()
	var written struct {
		SHA256 string `json:"sha256"`
	}
	c.runFiles(t, "write", map[string]any{"path": file, "label": label, "size": retainedPayloadBytes}, &written)
	if written.SHA256 != retainedDigest(label) {
		t.Fatalf("condition not established: %s holds %s, want %s", file, written.SHA256, retainedDigest(label))
	}
}

// observe reads the files at the paths from before the removal, the
// subvolume's directory and its metadata.
func (c *retainedCase) observe(t *testing.T, when string) observed {
	t.Helper()
	return c.observePaths(t, when,
		map[string]string{"live": c.livePath + "/data", "snapshot": c.snapshotPath + "/data"},
		map[string]string{"base": c.base, "trash": c.base + "/.trash"})
}

func (c *retainedCase) observePaths(t *testing.T, when string, files, dirs map[string]string) observed {
	t.Helper()
	var seen observed
	raw := c.runFiles(t, "observe", map[string]any{"files": files, "dirs": dirs, "meta": c.base + "/.meta"}, &seen)
	t.Logf("%s: %s", when, raw)
	return seen
}

func (c *retainedCase) runFiles(t *testing.T, mode string, spec, into any) string {
	t.Helper()
	data, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := c.lab.RunPython(c.lab.Ctx, into, filesProgram, mode, c.lab.FS.FilesystemName, string(data))
	if err != nil {
		t.Fatalf("%s: %v", mode, err)
	}
	return raw
}

// observed is the report of the program's "observe" mode.
type observed struct {
	Files map[string]fileSeen `json:"files"`
	Dirs  map[string]dirSeen  `json:"dirs"`
	Meta  metaSeen            `json:"meta"`
}

// waitFullMap waits until every pool of the cluster carries the full flag and
// every OSD has that osdmap, so that no OSD that has not seen the full map
// can accept a write from a client with an older map. It reads each OSD's
// newest map through its admin socket and returns the osdmap's epoch.
func waitFullMap(t *testing.T, lab *harness.Lab) uint32 {
	t.Helper()
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	waitCtx, stop := context.WithTimeout(lab.Ctx, 3*time.Minute)
	defer stop()
	var last string
	for {
		epoch, done, why := fullMapReached(waitCtx, lab.Cluster, osds)
		if done {
			return epoch
		}
		last = why
		select {
		case <-waitCtx.Done():
			t.Fatalf("condition not established: the full map did not reach every OSD: %v: %s", waitCtx.Err(), last)
		case <-time.After(time.Second):
		}
	}
}

// osdStatusScript prints the status of every OSD whose admin socket is in
// the container.
const osdStatusScript = `for s in /var/run/ceph/ceph-osd.*.asok; do timeout 10 ceph --admin-daemon "$s" status || exit 1; done`

// statusNumber is a number of an OSD's admin socket status, which some
// releases print as a JSON string.
type statusNumber uint32

func (n *statusNumber) UnmarshalJSON(data []byte) error {
	value, err := strconv.ParseUint(strings.Trim(string(data), `"`), 10, 32)
	*n = statusNumber(value)
	return err
}

// fullMapReached reads the osdmap and the newest map of each OSD once.
func fullMapReached(ctx context.Context, cluster *ceph.Container, osds []*ceph.OSDContainer) (uint32, bool, string) {
	data, err := cluster.Ceph(ctx, "osd", "dump", "--format", "json")
	if err != nil {
		return 0, false, err.Error()
	}
	var dump struct {
		Epoch uint32 `json:"epoch"`
		Pools []struct {
			Name  string `json:"pool_name"`
			Flags string `json:"flags_names"`
		} `json:"pools"`
		OSDs []struct {
			ID int `json:"osd"`
			Up int `json:"up"`
		} `json:"osds"`
	}
	if err := json.Unmarshal(data, &dump); err != nil {
		return 0, false, err.Error()
	}
	if dump.Epoch == 0 || len(dump.Pools) == 0 || len(dump.OSDs) == 0 {
		return 0, false, "the osdmap has no pools or no OSDs"
	}
	for _, pool := range dump.Pools {
		if !slices.Contains(strings.Split(pool.Flags, ","), "full") {
			return 0, false, fmt.Sprintf("pool %s has flags %q at epoch %d", pool.Name, pool.Flags, dump.Epoch)
		}
	}
	maps := map[int]uint32{}
	for _, osd := range osds {
		execCtx, stop := context.WithTimeout(ctx, 30*time.Second)
		code, reader, err := osd.Exec(execCtx, []string{"sh", "-c", osdStatusScript}, tcexec.Multiplexed())
		var out []byte
		if err == nil {
			out, err = io.ReadAll(reader)
		}
		stop()
		if err != nil || code != 0 {
			return 0, false, fmt.Sprintf("OSD status: exit %d, %v: %.512s", code, err, out)
		}
		decoder := json.NewDecoder(bytes.NewReader(out))
		for decoder.More() {
			var status struct {
				WhoAmI    *statusNumber `json:"whoami"`
				NewestMap statusNumber  `json:"newest_map"`
			}
			if err := decoder.Decode(&status); err != nil {
				return 0, false, fmt.Sprintf("OSD status: %v: %.512s", err, out)
			}
			if status.WhoAmI == nil {
				return 0, false, "missing OSD identity"
			}
			maps[int(*status.WhoAmI)] = uint32(status.NewestMap)
		}
	}
	for _, osd := range dump.OSDs {
		newest, ok := maps[osd.ID]
		switch {
		case osd.Up != 1:
			return 0, false, fmt.Sprintf("osd.%d is down", osd.ID)
		case !ok:
			return 0, false, fmt.Sprintf("osd.%d has no admin socket in the OSD containers", osd.ID)
		case newest < dump.Epoch:
			return 0, false, fmt.Sprintf("osd.%d has map %d, the full map is %d", osd.ID, newest, dump.Epoch)
		}
	}
	return dump.Epoch, true, ""
}

// waitHealth polls the cluster's health until done accepts its checks.
func waitHealth(t *testing.T, lab *harness.Lab, observer *ceph.Observer, done func(map[string]ceph.HealthCheck) bool) ceph.HealthSnapshot {
	t.Helper()
	waitCtx, stop := context.WithTimeout(lab.Ctx, 3*time.Minute)
	defer stop()
	var last ceph.HealthSnapshot
	for {
		snapshot, err := observer.HealthDetails(waitCtx)
		if err == nil {
			last = snapshot
			if done(snapshot.Checks) {
				return snapshot
			}
		}
		select {
		case <-waitCtx.Done():
			t.Fatalf("condition not established: the health checks %v did not change as required: %v (last error %v)", healthCodes(last), waitCtx.Err(), err)
		case <-time.After(time.Second):
		}
	}
}

// healthCodes are the codes of a health snapshot's checks.
func healthCodes(snapshot ceph.HealthSnapshot) []string {
	codes := make([]string, 0, len(snapshot.Checks))
	for code := range snapshot.Checks {
		codes = append(codes, code)
	}
	slices.Sort(codes)
	return codes
}
