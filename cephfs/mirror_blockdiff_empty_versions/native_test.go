package mirror_blockdiff_empty_versions_test

import (
	"bufio"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/cephfs"
	cephfsmirror "github.com/JSYoo5B/ceph-testcontainers-go/cephfs/mirror"
)

// blockdiffScript changes the files of the mirrored directory for a phase and
// takes a snapshot of it, or only reads a snapshot, and reports the snapshot.
//
//go:embed blockdiff.py
var blockdiffScript string

const (
	blockdiffDirectory = "/probe"
	// blockdiffThreshold is the mirror daemon's setting for the file size
	// up to which it copies a changed file whole instead of asking for its
	// changed blocks. Its default is far above the files used here.
	blockdiffThreshold = "cephfs_mirror_blockdiff_min_file_size"
	// blockdiffSyncWait bounds the wait for the trigger snapshot.
	blockdiffSyncWait = 4 * time.Minute
)

// TestCephFSMirrorBlockdiffAcrossEmptyObjectVersions reports whether the
// source MDS aborts when an incremental mirror synchronization asks for the
// changed blocks of a file whose two compared object versions are both empty.
func TestCephFSMirrorBlockdiffAcrossEmptyObjectVersions(t *testing.T) {
	// Given a mirrored directory whose snapshots s1 and s2 arrived. In s2 the
	// first object of the file f is empty after a version with data, and the
	// source MDS survived the blockdiff requests for that.
	lab := harness.Start(t)
	c := newBlockdiffCase(t, lab)
	baseline := c.source.take(t, "baseline", "s1")
	c.startMirror(t)
	c.requireArrived(t, baseline)
	control := c.requireControlSurvived(t, baseline, "s2")

	// When only f changes for s3, with an empty first object once more, and
	// the mirror asks the MDS for the blocks that changed between s2 and s3.
	c.stopMirrorDaemon(t)
	trigger := c.takeEmptyAgain(t, control, "s3")
	outcome := c.synchronize(t, trigger)

	// Then an affected MDS aborts in the aggregation of the object versions,
	// and a fixed one answers and s3 arrives.
	lab.Report(judgeBlockdiff(outcome))
}

// blockdiffCase is the source and the destination with the mirror between
// them.
type blockdiffCase struct {
	lab                 *harness.Lab
	source, destination site
	// mds is the only MDS of the source.
	mds    *cephfs.MDS
	mirror *cephfsmirror.Container
	daemon *cephfsmirror.Daemon
	// process is the MDS process that served the control.
	process mdsProcess
}

func newBlockdiffCase(t *testing.T, lab *harness.Lab) *blockdiffCase {
	t.Helper()
	c := &blockdiffCase{lab: lab, source: site{lab.On("source"), lab}, destination: site{lab.On("destination"), lab}}
	if n := len(c.source.FS.MDSs()); n != 1 {
		t.Fatalf("the source filesystem has %d MDS daemons, want one", n)
	}
	c.mds = c.source.FS.MDSs()[0]
	c.source.askForSmallFiles(t)
	return c
}

// startMirror starts a mirror with one daemon and removes it before the
// clusters.
func (c *blockdiffCase) startMirror(t *testing.T) {
	t.Helper()
	mirror, err := cephfsmirror.Run(c.lab.Ctx, c.lab.Image, cephfsmirror.WithConfig(cephfsmirror.Config{
		Source: c.source.Cluster, Destination: c.destination.Cluster,
		SourceFilesystem: c.source.FS.FilesystemName, DestinationFilesystem: c.destination.FS.FilesystemName,
		Directories: []string{blockdiffDirectory},
	}))
	if mirror != nil {
		t.Cleanup(func() {
			harness.ReleaseAfterDiagnostics(t, 2*time.Minute, func(ctx context.Context) {
				for _, daemon := range mirror.Daemons() {
					harness.LogContainer(t, ctx, "cephfs-mirror", daemon.Container)
				}
				harness.LogContainer(t, ctx, "source MDS", c.mds.Container)
			}, func(ctx context.Context) {
				if err := mirror.Terminate(ctx); err != nil {
					t.Errorf("terminate the CephFS mirror: %v", err)
				}
			})
		})
	}
	if err != nil {
		t.Fatal(err)
	}
	if n := len(mirror.Daemons()); n != 1 {
		t.Fatalf("the mirror has %d daemons, want one", n)
	}
	c.mirror, c.daemon = mirror, mirror.Daemons()[0]
}

// requireArrived waits until the mirror reports the snapshot as synchronized
// and requires the source's sizes and content on the destination.
func (c *blockdiffCase) requireArrived(t *testing.T, snapshot blockdiffSnapshot) {
	t.Helper()
	if status, err := c.mirror.WaitSnapshotSynced(c.lab.Ctx, blockdiffDirectory, cephfsmirror.Snapshot{ID: snapshot.ID, Name: snapshot.Name}); err != nil {
		t.Fatalf("condition not established: snapshot %s was not synchronized: %v: %+v", snapshot.Name, err, status)
	}
	if got := c.destination.script(t, "read", snapshot.Name); !snapshot.sameContent(got) {
		t.Fatalf("condition not established: the destination has %+v for snapshot %s, want the sizes and content of %+v", got, snapshot.Name, snapshot)
	}
}

// requireControlSurvived is the control: an empty head after a version with
// data (f), and a file with data in both versions (g), go through blockdiff
// requests that the MDS survives. It records the MDS process.
func (c *blockdiffCase) requireControlSurvived(t *testing.T, baseline blockdiffSnapshot, name string) blockdiffSnapshot {
	t.Helper()
	first, err := c.source.process(c.lab.Ctx, c.mds)
	if err != nil || !first.live() {
		t.Fatalf("condition not established: the source MDS is not a live process: %s: %v", first, err)
	}
	asked, err := c.source.requests(c.lab.Ctx, c.mds)
	if err != nil {
		t.Fatalf("condition not established: %v", err)
	}
	control := c.source.take(t, "control", name)
	c.requireArrived(t, control)
	for file, wantHead := range map[string]bool{"f": false, "g": true} {
		clone, head, err := c.source.versions(t, control.Files[file], baseline.ID)
		if err != nil || clone == 0 || (head > 0) != wantHead {
			t.Fatalf("condition not established: the first object of %s has %d bytes in snapshot %s and %d in its head (data in the head wanted: %t): %v", file, clone, baseline.Name, head, wantHead, err)
		}
	}
	served, err := c.source.requests(c.lab.Ctx, c.mds)
	if err != nil {
		t.Fatalf("condition not established: %v", err)
	}
	if served <= asked {
		t.Fatalf("condition not established: the mirror synchronized the control snapshot without a blockdiff request (%d served before, %d after)", asked, served)
	}
	if now, err := c.source.process(c.lab.Ctx, c.mds); err != nil || now != first {
		t.Fatalf("control failed: the source MDS process changed during the control snapshot: %s, then %s: %v", first, now, err)
	}
	t.Logf("control: snapshot %s synchronized with %d blockdiff requests; source MDS %s", control.Name, served-asked, first)
	c.process = first
	return control
}

func (c *blockdiffCase) stopMirrorDaemon(t *testing.T) {
	t.Helper()
	stop := 10 * time.Second
	if err := c.daemon.Stop(c.lab.Ctx, &stop); err != nil {
		t.Fatal(err)
	}
}

// takeEmptyAgain changes only f, so that its first object is empty in the
// control snapshot and in the new one, and takes the new snapshot.
func (c *blockdiffCase) takeEmptyAgain(t *testing.T, control blockdiffSnapshot, name string) blockdiffSnapshot {
	t.Helper()
	trigger := c.source.take(t, "trigger", name)
	if trigger.Files["g"] != control.Files["g"] || trigger.Files["f"].Inode != control.Files["f"].Inode {
		t.Fatalf("trigger not established: the trigger snapshot has %+v after %+v", trigger.Files, control.Files)
	}
	c.source.waitEmptyVersions(t, trigger.Files["f"], control)
	return trigger
}

// synchronize starts the mirror daemon again, waits for the end of the
// synchronization and reads what it left. The MDS must be the process of the
// control until then.
func (c *blockdiffCase) synchronize(t *testing.T, trigger blockdiffSnapshot) blockdiffOutcome {
	t.Helper()
	before, err := c.source.requests(c.lab.Ctx, c.mds)
	if err != nil {
		t.Fatalf("trigger not established: %v", err)
	}
	if now, err := c.source.process(c.lab.Ctx, c.mds); err != nil || now != c.process {
		t.Fatalf("trigger not established: the source MDS process changed before the trigger: %s, then %s: %v", c.process, now, err)
	}
	if err := c.daemon.Start(c.lab.Ctx); err != nil {
		t.Fatal(err)
	}
	got := blockdiffOutcome{Before: c.process, RequestsBefore: before, Source: trigger}
	got.Synced, got.Status = c.waitTrigger(t, trigger)

	if got.After, got.AfterErr = c.source.process(c.lab.Ctx, c.mds); got.AfterErr == nil && got.After.Running {
		got.RequestsAfter, got.RequestsErr = c.source.requests(c.lab.Ctx, c.mds)
		t.Logf("blockdiff requests of the live MDS: %d before the trigger, %d after (%v)", got.RequestsBefore, got.RequestsAfter, got.RequestsErr)
	}
	got.Log, got.LogErr = blockdiffLog(c.mds)
	got.Destination = c.destination.script(t, "read", trigger.Name)
	t.Logf("source MDS before: %s; after: %s (%v); matching MDS log lines: %d (%v); mirror: %s; destination snapshot %s present: %t",
		got.Before, got.After, got.AfterErr, len(got.Log), got.LogErr, got.Status, trigger.Name, got.Destination.Present)
	return got
}

// site is one cluster with its client container and its filesystem.
type site struct {
	harness.Site
	lab *harness.Lab
}

// script runs one phase of blockdiffScript and returns its report.
func (s site) script(t *testing.T, phase, snapshot string) blockdiffSnapshot {
	t.Helper()
	out := s.lab.ExecIn(s.Client, "python3", "-c", blockdiffScript, s.FS.FilesystemName, phase, snapshot)
	got, err := parseBlockdiffSnapshot([]byte(out))
	if err != nil {
		t.Fatalf("%s %s: %v", phase, snapshot, err)
	}
	if got.Name != snapshot {
		t.Fatalf("%s %s: the report is about snapshot %s", phase, snapshot, got.Name)
	}
	return got
}

// take changes the files as phase says and takes the snapshot.
func (s site) take(t *testing.T, phase, snapshot string) blockdiffSnapshot {
	t.Helper()
	got := s.script(t, phase, snapshot)
	if !got.Present {
		t.Fatalf("source snapshot %s: %+v", snapshot, got)
	}
	return got
}

// versions returns the sizes of the version of the file's first object that
// holds the snapshot previous, and of its head.
func (s site) versions(t *testing.T, file blockdiffFile, previous uint64) (clone, head uint64, err error) {
	t.Helper()
	object := fmt.Sprintf("%x.00000000", file.Inode)
	listing := s.lab.ExecIn(s.Client, "rados", "-p", s.FS.DataPool, "listsnaps", object, "--format", "json")
	return versionSizes([]byte(listing), previous)
}

// waitEmptyVersions waits until the first object of file is empty in the
// snapshot previous and in its head. The MDS truncates the object after it
// answers the client.
func (s site) waitEmptyVersions(t *testing.T, file blockdiffFile, previous blockdiffSnapshot) {
	t.Helper()
	deadline := time.Now().Add(time.Minute)
	for {
		clone, head, err := s.versions(t, file, previous.ID)
		if err == nil && clone == 0 && head == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("trigger not established: the first object of f has %d bytes in snapshot %s and %d in its head, want both empty: %v", clone, previous.Name, head, err)
		}
		pause(t, s.lab.Ctx, time.Second)
	}
}

// requests returns how many blockdiff requests the MDS served.
func (s site) requests(ctx context.Context, mds *cephfs.MDS) (uint64, error) {
	out, err := s.Cluster.Ceph(ctx, "tell", "mds."+mds.DaemonName, "perf", "dump", "mds_server")
	if err != nil {
		return 0, err
	}
	return blockdiffRequests(out)
}

// process reads the state of the MDS container and, while it runs, the GID of
// the filesystem's one active daemon, which must be this one.
func (s site) process(ctx context.Context, mds *cephfs.MDS) (mdsProcess, error) {
	state, err := mds.State(ctx)
	if err != nil {
		return mdsProcess{}, err
	}
	process := mdsProcess{Running: state.Running, Status: string(state.Status), ExitCode: state.ExitCode, StartedAt: state.StartedAt}
	if process.StartedAt == "" {
		return process, errors.New("the MDS container reports no start time")
	}
	if !process.Running {
		return process, nil
	}
	status, err := s.FS.MDSStatus(ctx)
	if err != nil {
		return process, err
	}
	if len(status.Active) != 1 || status.Active[0].Name != mds.DaemonName || status.Active[0].GID == 0 {
		return process, fmt.Errorf("the active MDS daemons are %+v, want only %s with a GID", status.Active, mds.DaemonName)
	}
	process.GID = status.Active[0].GID
	return process, nil
}

// askForSmallFiles makes a mirror daemon that copies small files whole ask
// for the changed blocks of a file of any size. A release without the setting
// always asks.
func (s site) askForSmallFiles(t *testing.T) {
	t.Helper()
	switch _, err := s.Cluster.Ceph(s.lab.Ctx, "config", "help", blockdiffThreshold); {
	case err == nil:
		if _, err := s.Cluster.Ceph(s.lab.Ctx, "config", "set", "client", blockdiffThreshold, "0"); err != nil {
			t.Fatal(err)
		}
		t.Logf("%s set to 0 for the mirror daemon", blockdiffThreshold)
	case errors.Is(err, fs.ErrNotExist):
		t.Logf("the image has no %s", blockdiffThreshold)
	default:
		t.Fatal(err)
	}
}

// waitTrigger waits until the mirror reports the snapshot as last
// synchronized, the MDS container stops running or blockdiffSyncWait passes.
// It returns whether the mirror reported the snapshot, and its last status.
func (c *blockdiffCase) waitTrigger(t *testing.T, trigger blockdiffSnapshot) (synced bool, last string) {
	t.Helper()
	deadline := time.Now().Add(blockdiffSyncWait)
	for {
		state, err := c.mds.State(c.lab.Ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !state.Running {
			return false, last
		}
		attempt, cancel := context.WithTimeout(c.lab.Ctx, 20*time.Second)
		status, err := c.mirror.DirectoryStatus(attempt, blockdiffDirectory)
		cancel()
		last = fmt.Sprintf("state %q, current %s, last synchronized %s, error %v", status.State, snapshotName(status.CurrentSnapshot), snapshotName(status.LastSyncedSnapshot), err)
		if done := status.LastSyncedSnapshot; done != nil && done.ID == trigger.ID && done.Name == trigger.Name {
			return true, last
		}
		if time.Now().After(deadline) {
			return false, last
		}
		pause(t, c.lab.Ctx, 2*time.Second)
	}
}

func snapshotName(snapshot *cephfsmirror.Snapshot) string {
	if snapshot == nil {
		return "none"
	}
	return fmt.Sprintf("%s(%d)", snapshot.Name, snapshot.ID)
}

func pause(t *testing.T, ctx context.Context, d time.Duration) {
	t.Helper()
	select {
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	case <-time.After(d):
	}
}

// blockdiffLog reads the MDS container's log to its end and returns, in
// their order, the distinct lines that contain the interval assertion or
// name the function that aggregates object versions. A log that cannot be
// opened or read to its end is an error, whatever was read of it.
func blockdiffLog(mds *cephfs.MDS) (found []string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	logs, err := mds.Logs(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, logs.Close()) }()
	scanner := bufio.NewScanner(logs)
	scanner.Buffer(make([]byte, 64<<10), 4<<20)
	for scanner.Scan() {
		line := scanner.Text()
		if (strings.Contains(line, blockdiffAssertion) || strings.Contains(line, blockdiffFrame)) && !slices.Contains(found, line) {
			found = append(found, line)
		}
	}
	return found, scanner.Err()
}
