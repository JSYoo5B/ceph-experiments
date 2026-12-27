package cephfs_mirror_daemon_redistribution_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	ceph "github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/cephfs"
	cephfsmirror "github.com/JSYoo5B/ceph-testcontainers-go/cephfs/mirror"
	"github.com/testcontainers/testcontainers-go"
	tcexec "github.com/testcontainers/testcontainers-go/exec"
)

// Read the expected checkpoint from the source native client. Destination snap
// IDs and mirror-reported last_synced_snap cannot supply this independent value.
func CephFSReadSourceSnapshot(t *testing.T, ctx context.Context, client testcontainers.Container, filesystem, script, directory, name string) cephfsmirror.Snapshot {
	t.Helper()
	raw := []byte(harness.ExecOutput(t, ctx, client, "python3", script, filesystem, "snapshot-checkpoint", directory, name))
	var checkpoint cephfsmirror.Snapshot
	if err := json.Unmarshal(raw, &checkpoint); err != nil || checkpoint.ID == 0 || checkpoint.ID > ^uint64(0)-2 || checkpoint.Name != name {
		t.Fatalf("invalid independent CephFS source snapshot %s/.snap/%s: data=%s error=%v", directory, name, raw, err)
	}
	return checkpoint
}

type filesystem struct {
	FilesystemName, MetadataPool string
	ID                           int
}

func startFilesystem(t *testing.T, ctx context.Context, cluster *ceph.Container, image string, pacific bool) filesystem {
	t.Helper()
	var fs filesystem
	if pacific {
		// Pacific lacks refuse_standby_for_another_fs. Each cluster has only
		// one filesystem and one MDS, so no standby isolation is necessary.
		fs.FilesystemName, fs.MetadataPool = "tc-cephfs", "metadata"
		for _, name := range []string{fs.MetadataPool, "data"} {
			if _, err := cluster.CreatePool(ctx, ceph.PoolConfig{Name: name}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := cluster.Ceph(ctx, "fs", "new", fs.FilesystemName, fs.MetadataPool, "data"); err != nil {
			t.Fatal(err)
		}
		mds, err := testcontainers.Run(ctx, image, cluster.WithClient(), testcontainers.WithEntrypoint("sh", "-ec"), testcontainers.WithCmd(`
mkdir -p /var/lib/ceph/mds/ceph-a /var/run/ceph
ceph auth get-or-create mds.a mon 'allow profile mds' mgr 'allow profile mds' osd 'allow rw tag cephfs *=*' mds allow -o /var/lib/ceph/mds/ceph-a/keyring
exec ceph-mds -f -i a --mds-join-fs tc-cephfs --mds-cache-memory-limit 134217728`))
		if mds != nil {
			testcontainers.CleanupContainer(t, mds)
		}
		if err != nil {
			t.Fatal(err)
		}
	} else {
		f, err := cephfs.Start(ctx, cluster, cephfs.Config{})
		if err != nil {
			t.Fatal(err)
		}
		fs.FilesystemName, fs.MetadataPool = f.FilesystemName, f.MetadataPool
	}
	observer, err := ceph.Observe(cluster)
	if err != nil {
		t.Fatal(err)
	}
	waitCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if err := observer.WaitForClean(waitCtx); err != nil {
		t.Fatal(err)
	}
	for {
		data, err := cluster.Ceph(waitCtx, "fs", "get", fs.FilesystemName, "--format", "json")
		if err != nil {
			t.Fatal(err)
		}
		var desc struct {
			ID     int `json:"id"`
			MDSMap struct {
				Info map[string]struct {
					State string `json:"state"`
				} `json:"info"`
			} `json:"mdsmap"`
		}
		if err := decode(data, &desc); err != nil || desc.ID <= 0 {
			t.Fatalf("filesystem identity: %v, ID %d", err, desc.ID)
		}
		for _, mds := range desc.MDSMap.Info {
			if mds.State == "up:active" {
				fs.ID = desc.ID
				return fs
			}
		}
		waitRedistributionSample(t, waitCtx)
	}
}

func CephFSAssertObservedIdentity(t *testing.T, status, expected cephfsmirror.DirectoryStatus, directory string) {
	t.Helper()
	if status.SourceFilesystem != expected.SourceFilesystem || status.DestinationFilesystem != expected.DestinationFilesystem ||
		status.SourceFilesystemID != expected.SourceFilesystemID || status.DestinationFilesystemID != expected.DestinationFilesystemID ||
		status.Directory != directory || status.PeerID != expected.PeerID {
		t.Fatalf("CephFS directory observation changed independent filesystem/peer identity: status=%+v expected=%+v directory=%s", status, expected, directory)
	}
	if status.Ready {
		watcherID, err := strconv.ParseUint(status.InstanceID, 10, 64)
		if err != nil || watcherID == 0 || status.MappingState != "mapped" || status.DaemonName == "" {
			t.Fatalf("ready CephFS directory lacks a mapped native owner: status=%+v", status)
		}
	}
}

func CephFSWaitObservedSnapshot(t *testing.T, ctx context.Context, mirror *cephfsmirror.Container, sourceClient testcontainers.Container, script string, expected cephfsmirror.DirectoryStatus, directory string, checkpoint cephfsmirror.Snapshot) cephfsmirror.DirectoryStatus {
	t.Helper()
	waitCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	ready, err := mirror.WaitDirectoryReady(waitCtx, directory)
	if err != nil || !ready.Ready {
		t.Fatalf("wait ready CephFS directory %s: status=%+v error=%v", directory, ready, err)
	}
	CephFSAssertObservedIdentity(t, ready, expected, directory)
	status, err := mirror.WaitSnapshotSynced(waitCtx, directory, checkpoint)
	if err != nil || !status.Ready || status.LastSyncedSnapshot == nil || *status.LastSyncedSnapshot != checkpoint {
		t.Fatalf("wait exact source CephFS snapshot %s/.snap/%s id=%d: status=%+v error=%v", directory, checkpoint.Name, checkpoint.ID, status, err)
	}
	CephFSAssertObservedIdentity(t, status, expected, directory)
	current := CephFSReadSourceSnapshot(t, waitCtx, sourceClient, expected.SourceFilesystem, script, directory, checkpoint.Name)
	if current != checkpoint {
		t.Fatalf("source CephFS snapshot was recreated during observation: before=%+v after=%+v", checkpoint, current)
	}
	t.Logf("public CephFS directory checkpoint: directory=%s peer=%s owner=%s watcher=%s source_snap=%d/%s problems=%v", directory, status.PeerID, status.DaemonName, status.InstanceID, checkpoint.ID, checkpoint.Name, status.DaemonProblems)
	return status
}

func CephFSWaitForMirrorDaemonAssignments(t *testing.T, ctx context.Context, source *ceph.Container, filesystem, peerID string, directories []string, daemonCount int) map[string]string {
	t.Helper()
	waitCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	last := ""
	for {
		owners, detail, err := cephFSObserveMirrorDaemonAssignments(waitCtx, source, filesystem, peerID, directories, daemonCount)
		last = detail
		if err == nil {
			t.Logf("native CephFS mirror assignments (%d instances): %s", daemonCount, detail)
			return owners
		}
		last += " error=" + err.Error()
		select {
		case <-waitCtx.Done():
			t.Fatalf("native CephFS mirror assignments did not converge: %s", last)
		case <-time.After(time.Second):
		}
	}
}

func cephFSObserveMirrorDaemonAssignments(ctx context.Context, source *ceph.Container, filesystem, peerID string, directories []string, daemonCount int) (map[string]string, string, error) {
	distributionData, err := source.Ceph(ctx, "fs", "snapshot", "mirror", "show", "distribution", filesystem)
	if err != nil {
		return nil, "", err
	}
	var distribution struct {
		Mapping map[string]string `json:"mapping"`
	}
	if err := decode(distributionData, &distribution); err != nil {
		return nil, string(distributionData), err
	}
	if len(distribution.Mapping) != daemonCount {
		return nil, string(distributionData), fmt.Errorf("native instance count=%d want=%d", len(distribution.Mapping), daemonCount)
	}
	counts := map[string]int{}
	for id, summary := range distribution.Mapping {
		count, err := strconv.Atoi(strings.TrimSuffix(summary, " directories"))
		counts[id] = count
		if id == "" || err != nil || count <= 0 || summary != fmt.Sprintf("%d directories", count) {
			return nil, string(distributionData), fmt.Errorf("instance %q has no positive assignment: %q", id, summary)
		}
	}
	owners := make(map[string]string, len(directories))
	for _, directory := range directories {
		data, err := source.Ceph(ctx, "fs", "snapshot", "mirror", "dirmap", filesystem, directory)
		if err != nil {
			return nil, string(distributionData), err
		}
		var mapping struct {
			State      string `json:"state"`
			InstanceID string `json:"instance_id"`
		}
		if err := decode(data, &mapping); err != nil {
			return nil, string(data), err
		}
		if _, exists := distribution.Mapping[mapping.InstanceID]; mapping.State != "mapped" || !exists {
			return nil, string(data), fmt.Errorf("directory %s is not mapped to a current native instance", directory)
		}
		owners[directory] = mapping.InstanceID
		counts[mapping.InstanceID]--
	}
	for id, remaining := range counts {
		if remaining != 0 {
			return nil, string(distributionData), fmt.Errorf("dirmap disagrees for instance %s", id)
		}
	}
	statusData, err := daemonStatus(ctx, source, filesystem)
	if err != nil {
		return nil, string(distributionData), err
	}
	registered, err := registeredWithPeer(statusData, filesystem, peerID)
	if err != nil {
		return nil, string(statusData), err
	}
	// Daemon service sessions and per-filesystem watchers use separate RADOS
	// GIDs. Directory mappings above refer to watchers; service status only
	// proves shared peer discovery and may retain a stopped service briefly.
	if len(registered) < daemonCount {
		return nil, string(statusData), fmt.Errorf("registered native services with shared peer=%d want at least=%d", len(registered), daemonCount)
	}
	return owners, string(distributionData), nil
}

func CephFSWaitForDaemonSnapshots(t *testing.T, ctx context.Context, client testcontainers.Container, filesystem, snapshot string) {
	t.Helper()
	waitCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	last := ""
	for {
		code, reader, err := client.Exec(waitCtx, []string{"python3", "/tmp/cephfs-mirror-daemons.py", filesystem, "verify", snapshot}, tcexec.Multiplexed())
		if err == nil {
			output, readErr := io.ReadAll(reader)
			last = string(output)
			if readErr == nil && code == 0 {
				return
			}
		} else {
			last = err.Error()
		}
		select {
		case <-waitCtx.Done():
			t.Fatalf("CephFS daemon snapshot %s did not deliver four directories' exact bytes: %s", snapshot, last)
		case <-time.After(time.Second):
		}
	}
}

const CephFSMirrorDaemonScript = `import cephfs
import json
import os
import sys

filesystem, phase, *args = sys.argv[1:]
fs = cephfs.LibCephFS(conffile='/etc/ceph/ceph.conf', auth_id='admin')
fs.conf_set('client_mount_timeout', '30')
fs.mount(filesystem_name=filesystem.encode())
directories = ['/daemon-a', '/daemon-b', '/daemon-c', '/daemon-d']
def payload(directory):
    return (snapshot + ':' + directory + ':').encode() * 1024 + bytes(range(256))
try:
    if phase == 'snapshot-checkpoint':
        root, name = args
        assert root.startswith('/') and '\x00' not in root, 'invalid snapshot root'
        assert name and name not in ('.', '..') and '/' not in name and '\x00' not in name, 'invalid snapshot name'
        snapshot_path = root.rstrip('/') + '/.snap/' + name
        info = fs.snap_info(snapshot_path)
        snapshot_id = info['id']
        assert type(snapshot_id) is int and 1 <= snapshot_id <= 18446744073709551613, 'invalid source snapshot ID'
        print(json.dumps({'id': snapshot_id, 'name': name}, sort_keys=True))
    else:
        snapshot, = args
        failures = []
        for directory in directories:
            root = directory.encode()
            path = root + b'/.snap/' + snapshot.encode()
            if phase == 'checkpoint':
                try:
                    fs.mkdir(root, 0o755)
                except cephfs.ObjectExists:
                    pass
                fd = fs.open(root + b'/payload', os.O_CREAT | os.O_WRONLY | os.O_TRUNC, 0o640)
                try:
                    data = payload(directory)
                    assert fs.write(fd, data, 0) == len(data)
                    fs.fsync(fd, False)
                finally:
                    fs.close(fd)
                fs.sync_fs()
                fs.mkdir(path, 0o755)
            elif phase == 'verify':
                try:
                    fd = fs.open(path + b'/payload', os.O_RDONLY)
                    try:
                        expected = payload(directory)
                        actual = fs.read(fd, 0, len(expected) + 1)
                    finally:
                        fs.close(fd)
                    result = 'matched' if actual == expected else 'byte mismatch'
                except cephfs.Error as error:
                    result = "read failed: " + str(error)
                print(directory, result, flush=True)
                if result != 'matched':
                    failures.append(directory)
            else:
                raise AssertionError('unknown phase: ' + phase)
        if failures:
            raise AssertionError('missing or wrong payloads: ' + repr(failures))
        print(phase + ' ' + snapshot + ': four directory snapshots checked')
finally:
    fs.shutdown()
`

func CephFSOriginalProcessWatchers(ctx context.Context, source *ceph.Container, pool string) (map[string]string, error) {
	client, err := source.ClientContainer(ctx)
	if err != nil {
		return nil, err
	}
	data, err := CephFSOriginalProcessExec(ctx, client, "rados", "--pool", pool, "listwatchers", "cephfs_mirror")
	if err != nil {
		return nil, err
	}
	result := make(map[string]string)
	addresses := make(map[string]bool)
	if strings.TrimSpace(string(data)) == "" {
		return result, nil
	}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 3 || !strings.HasPrefix(fields[0], "watcher=") || !strings.HasPrefix(fields[1], "client.") || !strings.HasPrefix(fields[2], "cookie=") {
			return nil, errors.New("complete native watcher output malformed")
		}
		address, gid := strings.TrimPrefix(fields[0], "watcher="), strings.TrimPrefix(fields[1], "client.")
		number, err := strconv.ParseUint(gid, 10, 64)
		_, cookieErr := strconv.ParseUint(strings.TrimPrefix(fields[2], "cookie="), 10, 64)
		_, duplicate := result[gid]
		if address == "" || err != nil || number == 0 || strconv.FormatUint(number, 10) != gid || cookieErr != nil || duplicate || addresses[address] {
			return nil, errors.New("complete native watcher identity is malformed or duplicated")
		}
		result[gid], addresses[address] = address, true
	}
	return result, nil
}

func CephFSOriginalProcessExec(ctx context.Context, client testcontainers.Container, args ...string) ([]byte, error) {
	code, r, err := client.Exec(ctx, args, tcexec.Multiplexed())
	if err != nil {
		return nil, err
	}
	out, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	if code != 0 {
		return nil, fmt.Errorf("%s exited %d: %s", args[0], code, out)
	}
	return out, ctx.Err()
}

func daemonStatus(ctx context.Context, source *ceph.Container, filesystem string) ([]byte, error) {
	args := []string{"fs", "snapshot", "mirror", "daemon", "status"}
	facts, err := ceph.FactsOf(source)
	if err != nil {
		return nil, err
	}
	if facts.CephVersion == "16.2.6" {
		args = append(args, filesystem)
	}
	return source.Ceph(ctx, args...)
}
