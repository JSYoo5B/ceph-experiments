package cephfs_mirror_blockdiff_empty_versions_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	ceph "github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/cephfs"
	cephfsmirror "github.com/JSYoo5B/ceph-testcontainers-go/cephfs/mirror"
	"github.com/testcontainers/testcontainers-go"
)

// blockdiffScript changes the files of the mirrored directory, takes a
// snapshot of it and reports the snapshot, or only reports a snapshot
// ("read"). The directory holds f, the trigger file, and g, a file that
// always has data.
//
//   - baseline: both files get 1 MiB of data.
//   - control: f is truncated to nothing and extended to 4096 bytes without
//     data, so its first object is empty after a version with data; the
//     first 64 KiB of g are rewritten.
//   - trigger: one byte is written to f and flushed, which makes the object
//     store keep the empty object as the version of the previous snapshot;
//     then f is truncated and extended as before, so the head is empty too.
//     g is not touched, so f is the only changed file of the snapshot.
const blockdiffScript = `import cephfs,hashlib,json,os,sys
filesystem,phase,snapshot=sys.argv[1:4]
fs=cephfs.LibCephFS(conffile='/etc/ceph/ceph.conf',auth_id='admin')
fs.conf_set('client_mount_timeout','30')
fs.mount(filesystem_name=filesystem.encode())
root,mib='/probe',1<<20
def write(path,data,flags=os.O_WRONLY):
    fd=fs.open(path,flags,0o640)
    try:
        assert fs.write(fd,data,0)==len(data)
        fs.fsync(fd,False)
    finally:
        fs.close(fd)
def hole(path):
    fs.truncate(path,0)
    fs.truncate(path,4096)
def read(directory):
    files={}
    for name in ('f','g'):
        path=directory+'/'+name
        fd=fs.open(path,os.O_RDONLY)
        try:
            digest,offset=hashlib.sha256(),0
            while True:
                data=fs.read(fd,offset,mib)
                if not data:
                    break
                digest.update(data)
                offset+=len(data)
        finally:
            fs.close(fd)
        status=fs.stat(path)
        assert status.st_size==offset,'size %d, read %d bytes: %s'%(status.st_size,offset,path)
        files[name]={'ino':status.st_ino,'size':offset,'sha256':digest.hexdigest()}
    return files
try:
    path=root+'/.snap/'+snapshot
    if phase=='baseline':
        fs.mkdir(root,0o755)
        write(root+'/f',b'f'*mib,os.O_CREAT|os.O_WRONLY)
        write(root+'/g',b'g'*mib,os.O_CREAT|os.O_WRONLY)
    elif phase=='control':
        hole(root+'/f')
        write(root+'/g',b'2'*65536)
    elif phase=='trigger':
        write(root+'/f',b'x')
        hole(root+'/f')
    else:
        assert phase=='read','unknown phase: '+phase
    if phase!='read':
        fs.sync_fs()
        fs.mkdir(path,0o755)
    try:
        info=fs.snap_info(path)
    except cephfs.ObjectNotFound:
        print(json.dumps({'present':False,'name':snapshot}))
    else:
        print(json.dumps({'present':True,'id':info['id'],'name':snapshot,'files':read(path)}))
finally:
    fs.shutdown()
`

const (
	blockdiffScriptPath = "/tmp/blockdiff-empty-versions.py"
	blockdiffDirectory  = "/probe"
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
//
// The baseline snapshot s1 and the control snapshot s2 must arrive first. In
// s2 the trigger file's first object is empty after a version with data, and a
// second file has data in both versions. In the trigger snapshot s3 only the
// trigger file changed, with an empty object version on either side.
func TestCephFSMirrorBlockdiffAcrossEmptyObjectVersions(t *testing.T) {
	image := experiment.Image(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Minute)
	defer cancel()
	source, destination := newSite(t, ctx, image), newSite(t, ctx, image)
	t.Logf("client: %s", harness.ExecOutput(t, ctx, source.client, "ceph", "--version"))
	if n := len(source.fs.MDSs()); n != 1 {
		t.Fatalf("the source filesystem has %d MDS daemons, want one", n)
	}
	mds := source.fs.MDSs()[0]
	askForSmallFiles(t, ctx, source.cluster)

	baseline := source.take(t, ctx, "baseline", "s1")
	mirror, err := cephfsmirror.Run(ctx, image, cephfsmirror.WithConfig(cephfsmirror.Config{
		Source: source.cluster, Destination: destination.cluster,
		SourceFilesystem: source.fs.FilesystemName, DestinationFilesystem: destination.fs.FilesystemName,
		Directories: []string{blockdiffDirectory},
	}))
	if mirror != nil {
		t.Cleanup(func() {
			if t.Failed() {
				for _, daemon := range mirror.Daemons() {
					logTail(t, "cephfs-mirror", daemon)
				}
				logTail(t, "source MDS", mds)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			if err := mirror.Terminate(ctx); err != nil {
				t.Errorf("terminate the CephFS mirror: %v", err)
			}
		})
	}
	if err != nil {
		t.Fatal(err)
	}
	if n := len(mirror.Daemons()); n != 1 {
		t.Fatalf("the mirror has %d daemons, want one", n)
	}
	daemon := mirror.Daemons()[0]
	synced := func(snapshot blockdiffSnapshot) {
		t.Helper()
		if status, err := mirror.WaitSnapshotSynced(ctx, blockdiffDirectory, cephfsmirror.Snapshot{ID: snapshot.ID, Name: snapshot.Name}); err != nil {
			t.Fatalf("condition not established: snapshot %s was not synchronized: %v: %+v", snapshot.Name, err, status)
		}
		if got := destination.script(t, ctx, "read", snapshot.Name); !snapshot.sameContent(got) {
			t.Fatalf("condition not established: the destination has %+v for snapshot %s, want the sizes and content of %+v", got, snapshot.Name, snapshot)
		}
	}
	synced(baseline)

	// The control: an empty head after a version with data, and a file with
	// data in both versions, go through blockdiff requests that the MDS
	// survives.
	first, err := source.process(ctx, mds)
	if err != nil || !first.live() {
		t.Fatalf("condition not established: the source MDS is not a live process: %s: %v", first, err)
	}
	asked, err := source.requests(ctx, mds)
	if err != nil {
		t.Fatalf("condition not established: %v", err)
	}
	control := source.take(t, ctx, "control", "s2")
	synced(control)
	for name, wantHead := range map[string]bool{"f": false, "g": true} {
		clone, head, err := source.versions(t, ctx, control.Files[name], baseline.ID)
		if err != nil || clone == 0 || (head > 0) != wantHead {
			t.Fatalf("condition not established: the first object of %s has %d bytes in snapshot %s and %d in its head (data in the head wanted: %t): %v", name, clone, baseline.Name, head, wantHead, err)
		}
	}
	afterControl, err := source.requests(ctx, mds)
	if err != nil {
		t.Fatalf("condition not established: %v", err)
	}
	if afterControl <= asked {
		t.Fatalf("condition not established: the mirror synchronized the control snapshot without a blockdiff request (%d served before, %d after)", asked, afterControl)
	}
	if now, err := source.process(ctx, mds); err != nil || now != first {
		t.Fatalf("control failed: the source MDS process changed during the control snapshot: %s, then %s: %v", first, now, err)
	}
	t.Logf("control: snapshot %s synchronized with %d blockdiff requests; source MDS %s", control.Name, afterControl-asked, first)

	// The trigger: with the mirror daemon stopped, only f changes, so that
	// its first object is empty in the control snapshot and in the new one.
	// Then the daemon synchronizes the new snapshot.
	stop := 10 * time.Second
	if err := daemon.Stop(ctx, &stop); err != nil {
		t.Fatal(err)
	}
	trigger := source.take(t, ctx, "trigger", "s3")
	if trigger.Files["g"] != control.Files["g"] || trigger.Files["f"].Inode != control.Files["f"].Inode {
		t.Fatalf("trigger not established: the trigger snapshot has %+v after %+v", trigger.Files, control.Files)
	}
	source.waitEmptyVersions(t, ctx, trigger.Files["f"], control)
	before, err := source.requests(ctx, mds)
	if err != nil {
		t.Fatalf("trigger not established: %v", err)
	}
	if now, err := source.process(ctx, mds); err != nil || now != first {
		t.Fatalf("trigger not established: the source MDS process changed before the trigger: %s, then %s: %v", first, now, err)
	}
	if err := daemon.Start(ctx); err != nil {
		t.Fatal(err)
	}
	got := blockdiffOutcome{Before: first, RequestsBefore: before, Source: trigger}
	got.Synced, got.Status = waitTrigger(t, ctx, mirror, mds, trigger)

	if got.After, got.AfterErr = source.process(ctx, mds); got.AfterErr == nil && got.After.Running {
		got.RequestsAfter, got.RequestsErr = source.requests(ctx, mds)
		t.Logf("blockdiff requests of the live MDS: %d before the trigger, %d after (%v)", got.RequestsBefore, got.RequestsAfter, got.RequestsErr)
	}
	got.Log, got.LogErr = blockdiffLog(mds)
	got.Destination = destination.script(t, ctx, "read", trigger.Name)
	t.Logf("source MDS before: %s; after: %s (%v); matching MDS log lines: %d (%v); mirror: %s; destination snapshot %s present: %t",
		got.Before, got.After, got.AfterErr, len(got.Log), got.LogErr, got.Status, trigger.Name, got.Destination.Present)
	symptoms, err := judgeBlockdiff(got)
	if err != nil {
		t.Fatal(err)
	}
	experiment.Report(t, "cephfs_mirror_blockdiff_empty_versions", image, symptoms)
}

// site is one cluster with its client container and its filesystem.
type site struct {
	cluster *ceph.Container
	client  testcontainers.Container
	fs      *cephfs.Filesystem
}

func newSite(t *testing.T, ctx context.Context, image string) site {
	t.Helper()
	cluster, client := harness.NewSingleImageCluster(t, ceph.Run, image,
		harness.FunctionalOSDConfig(t), ceph.WithClusterConfig(ceph.ClusterConfig{}.WithOSDCount(1)))
	filesystem, err := cephfs.Start(ctx, cluster, cephfs.Config{})
	if err != nil {
		t.Fatal(err)
	}
	observer, err := ceph.Observe(cluster)
	if err != nil {
		t.Fatal(err)
	}
	if err := observer.WaitForClean(ctx); err != nil {
		t.Fatal(err)
	}
	if err := client.CopyToContainer(ctx, []byte(blockdiffScript), blockdiffScriptPath, 0o600); err != nil {
		t.Fatal(err)
	}
	return site{cluster, client, filesystem}
}

// script runs one phase of blockdiffScript and returns its report.
func (s site) script(t *testing.T, ctx context.Context, phase, snapshot string) blockdiffSnapshot {
	t.Helper()
	out := harness.ExecOutput(t, ctx, s.client, "python3", blockdiffScriptPath, s.fs.FilesystemName, phase, snapshot)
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
func (s site) take(t *testing.T, ctx context.Context, phase, snapshot string) blockdiffSnapshot {
	t.Helper()
	got := s.script(t, ctx, phase, snapshot)
	if !got.Present {
		t.Fatalf("source snapshot %s: %+v", snapshot, got)
	}
	return got
}

// versions returns the sizes of the version of the file's first object that
// holds the snapshot previous, and of its head.
func (s site) versions(t *testing.T, ctx context.Context, file blockdiffFile, previous uint64) (clone, head uint64, err error) {
	t.Helper()
	object := fmt.Sprintf("%x.00000000", file.Inode)
	listing := harness.ExecOutput(t, ctx, s.client, "rados", "-p", s.fs.DataPool, "listsnaps", object, "--format", "json")
	return versionSizes([]byte(listing), previous)
}

// waitEmptyVersions waits until the first object of file is empty in the
// snapshot previous and in its head. The MDS truncates the object after it
// answers the client.
func (s site) waitEmptyVersions(t *testing.T, ctx context.Context, file blockdiffFile, previous blockdiffSnapshot) {
	t.Helper()
	deadline := time.Now().Add(time.Minute)
	for {
		clone, head, err := s.versions(t, ctx, file, previous.ID)
		if err == nil && clone == 0 && head == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("trigger not established: the first object of f has %d bytes in snapshot %s and %d in its head, want both empty: %v", clone, previous.Name, head, err)
		}
		pause(t, ctx, time.Second)
	}
}

// requests returns how many blockdiff requests the MDS served.
func (s site) requests(ctx context.Context, mds *cephfs.MDS) (uint64, error) {
	out, err := s.cluster.Ceph(ctx, "tell", "mds."+mds.DaemonName, "perf", "dump", "mds_server")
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
	status, err := s.fs.MDSStatus(ctx)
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
func askForSmallFiles(t *testing.T, ctx context.Context, source *ceph.Container) {
	t.Helper()
	switch _, err := source.Ceph(ctx, "config", "help", blockdiffThreshold); {
	case err == nil:
		if _, err := source.Ceph(ctx, "config", "set", "client", blockdiffThreshold, "0"); err != nil {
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
func waitTrigger(t *testing.T, ctx context.Context, mirror *cephfsmirror.Container, mds *cephfs.MDS, trigger blockdiffSnapshot) (synced bool, last string) {
	t.Helper()
	deadline := time.Now().Add(blockdiffSyncWait)
	for {
		state, err := mds.State(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !state.Running {
			return false, last
		}
		attempt, cancel := context.WithTimeout(ctx, 20*time.Second)
		status, err := mirror.DirectoryStatus(attempt, blockdiffDirectory)
		cancel()
		last = fmt.Sprintf("state %q, current %s, last synchronized %s, error %v", status.State, snapshotName(status.CurrentSnapshot), snapshotName(status.LastSyncedSnapshot), err)
		if done := status.LastSyncedSnapshot; done != nil && done.ID == trigger.ID && done.Name == trigger.Name {
			return true, last
		}
		if time.Now().After(deadline) {
			return false, last
		}
		pause(t, ctx, 2*time.Second)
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

// logTail logs the last 16 KiB of a container's log for a failed run.
func logTail(t *testing.T, name string, ctr testcontainers.Container) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	logs, err := ctr.Logs(ctx)
	if err != nil {
		t.Logf("%s log unavailable: %v", name, err)
		return
	}
	defer func() { _ = logs.Close() }()
	data, err := io.ReadAll(logs)
	t.Logf("%s log (%v): %s", name, err, data[max(0, len(data)-16<<10):])
}
