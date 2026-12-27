package cephfs_mirror_daemon_redistribution_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	ceph "github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	cephfsmirror "github.com/JSYoo5B/ceph-testcontainers-go/cephfs/mirror"
	"github.com/testcontainers/testcontainers-go"
)

func TestHostNetworkCephFSMirrorDaemonTopology(t *testing.T) {
	testDaemonRedistribution(t, "host", true)
}

func TestMultiClusterCephFSMirrorDaemonTopology(t *testing.T) {
	testDaemonRedistribution(t, "bridge", false)
}

func testDaemonRedistribution(t *testing.T, network string, host bool) {
	image := experiment.Image(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Minute)
	defer cancel()
	t.Logf("CEPHFS_MIRROR_DAEMON_REDISTRIBUTION image=%s network=%s", image, network)
	opts := []testcontainers.ContainerCustomizer{ceph.WithClusterConfig(ceph.ClusterConfig{}.WithOSDCount(1))}
	if host {
		opts = append(opts, ceph.WithHostNetwork())
	}
	clusters := make([]*ceph.Container, 2)
	clients := make([]testcontainers.Container, 2)
	fsids := make([]string, 2)
	for i := range clusters {
		cluster, client := harness.NewSingleImageCluster(t, ceph.Run, image, opts...)
		clusters[i], clients[i], fsids[i] = cluster, client, harness.ExecOutput(t, ctx, client, "ceph", "fsid")
	}
	if fsids[0] == "" || fsids[1] == "" || fsids[0] == fsids[1] {
		t.Fatalf("source and destination are not independent Ceph clusters: FSIDs %v", fsids)
	}
	source, destination, sourceClient, destinationClient := clusters[0], clusters[1], clients[0], clients[1]
	facts, err := ceph.FactsOf(source)
	if err != nil {
		t.Fatal(err)
	}
	pacific := strings.HasPrefix(facts.CephVersion, "16.")
	scopedStatus := facts.CephVersion == "16.2.6"
	sourceFS := startFilesystem(t, ctx, source, image, pacific)
	destinationFS := startFilesystem(t, ctx, destination, image, pacific)
	expected := cephfsmirror.DirectoryStatus{
		SourceFilesystem: sourceFS.FilesystemName, DestinationFilesystem: destinationFS.FilesystemName,
		SourceFilesystemID: sourceFS.ID, DestinationFilesystemID: destinationFS.ID,
	}
	for _, client := range clients {
		if err := client.CopyToContainer(ctx, []byte(CephFSMirrorDaemonScript), "/tmp/cephfs-mirror-daemons.py", 0o600); err != nil {
			t.Fatal(err)
		}
	}
	directories := []string{"/daemon-a", "/daemon-b", "/daemon-c", "/daemon-d"}
	checkpoint := func(name string) map[string]cephfsmirror.Snapshot {
		t.Helper()
		harness.ExecOutput(t, ctx, sourceClient, "python3", "/tmp/cephfs-mirror-daemons.py", sourceFS.FilesystemName, "checkpoint", name)
		checkpoints := make(map[string]cephfsmirror.Snapshot, len(directories))
		for _, directory := range directories {
			checkpoints[directory] = CephFSReadSourceSnapshot(t, ctx, sourceClient, sourceFS.FilesystemName, "/tmp/cephfs-mirror-daemons.py", directory, name)
		}
		return checkpoints
	}
	initial := checkpoint("initial")
	config := cephfsmirror.Config{
		Source: source, Destination: destination,
		SourceFilesystem: sourceFS.FilesystemName, DestinationFilesystem: destinationFS.FilesystemName,
		Directories: directories, DaemonCount: 2,
	}
	// Pacific 16.2.6 daemon status requires the filesystem argument. Bootstrap one
	// policy, then start both daemons explicitly and check peer discovery
	// before admitting the other paths.
	if scopedStatus {
		config.NoInitialDaemons, config.DaemonCount, config.Directories = true, 0, directories[:1]
	}
	mirror, err := cephfsmirror.Run(ctx, image, cephfsmirror.WithConfig(config))
	if mirror != nil {
		t.Cleanup(func() {
			harness.ReleaseAfterDiagnostics(t, 2*time.Minute, func(ctx context.Context) {
				for _, daemon := range mirror.Daemons() {
					harness.LogContainer(t, ctx, "cephfs-mirror "+daemon.DaemonName, daemon.Container)
				}
				// The source MGR assigns the directories. Read it before
				// the termination of the mirror adds to its log.
				managers, err := source.Managers(ctx)
				if err != nil {
					t.Logf("source MGR inventory unavailable: %v", err)
				}
				for _, manager := range managers {
					if manager != nil {
						harness.LogContainer(t, ctx, "source mgr."+manager.DaemonName, manager.Container)
					}
				}
			}, func(ctx context.Context) {
				if err := mirror.Terminate(ctx); err != nil {
					t.Errorf("terminate CephFS mirror daemon topology: %v", err)
				}
			})
		})
	}
	if err != nil {
		t.Fatal(err)
	}
	if scopedStatus {
		for _, name := range []string{"a", "b"} {
			if _, err := mirror.AddDaemon(ctx, name); err != nil {
				t.Fatal(err)
			}
		}
	}
	daemons := mirror.Daemons()
	if len(daemons) != 2 || daemons[0].DaemonName != "a" || daemons[1].DaemonName != "b" || mirror.Container != daemons[0] {
		t.Fatalf("initial two-daemon inventory: %+v", daemons)
	}
	peers, err := mirror.PeerIDs(ctx)
	if err != nil || len(peers) != 1 {
		t.Fatalf("shared mirror peer policy: peers=%v error=%v", peers, err)
	}
	peerID := peers[0]
	expected.PeerID = peerID
	sample := func(owned ...*cephfsmirror.Daemon) (redistributionMembership, error) {
		return sampleRedistributionMembership(ctx, source, sourceFS.FilesystemName, sourceFS.MetadataPool,
			sourceFS.ID, peerID, strings.TrimPrefix(mirror.SourceClientEntity, "client."), owned)
	}
	waitMembership := func(condition string, owned []*cephfsmirror.Daemon, accept func(redistributionMembership) bool) redistributionMembership {
		t.Helper()
		deadline := time.Now().Add(3 * time.Minute)
		for {
			member, err := sample(owned...)
			if err == nil && accept(member) {
				return member
			}
			if time.Now().After(deadline) {
				t.Fatalf("condition not established: %s; last membership %+v: %v", condition, member, err)
			}
			waitRedistributionSample(t, ctx)
		}
	}
	initialPair := waitMembership("initial pair registered", daemons, func(m redistributionMembership) bool { return len(m.services) == 2 && len(m.watchers) == 2 })
	if scopedStatus {
		for _, dir := range directories[1:] {
			if err := mirror.AddDirectory(ctx, dir); err != nil {
				t.Fatal(err)
			}
		}
	}

	waitCheckpoints := func(checkpoints map[string]cephfsmirror.Snapshot, owners map[string]string, stoppedMember string) {
		t.Helper()
		for _, directory := range directories {
			status := CephFSWaitObservedSnapshot(t, ctx, mirror, sourceClient, "/tmp/cephfs-mirror-daemons.py", expected, directory, checkpoints[directory])
			if status.InstanceID != owners[directory] {
				t.Fatalf("public CephFS directory owner disagrees with independent native dirmap: directory=%s status=%+v owners=%v", directory, status, owners)
			}
			if stoppedMember != "" {
				if status.DaemonName == stoppedMember || status.DaemonProblems[stoppedMember] == "" {
					t.Fatalf("public CephFS checkpoint lost unrelated stopped member: directory=%s status=%+v", directory, status)
				}
				observed, observationErr := mirror.DirectoryStatus(ctx, directory)
				if observationErr == nil || !observed.Ready || observed.DaemonProblems[stoppedMember] == "" || observed.DaemonName == stoppedMember || observed.InstanceID != owners[directory] {
					t.Fatalf("CephFS partial member status did not retain live selected owner and stopped member problem: status=%+v error=%v", observed, observationErr)
				}
				CephFSAssertObservedIdentity(t, observed, expected, directory)
			}
		}
	}

	// Control: the initial snapshots arrive, and the admin socket of the
	// first daemon agrees with the MGR map.
	owners := CephFSWaitForMirrorDaemonAssignments(t, ctx, source, sourceFS.FilesystemName, peerID, directories, 2)
	waitCheckpoints(initial, owners, "")
	CephFSWaitForDaemonSnapshots(t, ctx, destinationClient, destinationFS.FilesystemName, "initial")
	admin := harness.ExecOutput(t, ctx, daemons[0], "ceph", "--admin-daemon", "/var/run/ceph/cephfs-mirror.asok", "fs", "mirror", "peer", "status", fmt.Sprintf("%s@%d", sourceFS.FilesystemName, sourceFS.ID), peerID)
	ownedDirectories, err := CephFSPeerStatusDirectories([]byte(admin), peerID)
	if err != nil || len(ownedDirectories) == 0 {
		t.Fatalf("first daemon owns no native directories: data=%s error=%v", admin, err)
	}
	stoppedID := ""
	for directory := range ownedDirectories {
		owner := owners[directory]
		if owner == "" || (stoppedID != "" && owner != stoppedID) {
			t.Fatalf("admin directory assignments disagree with native MGR map: admin=%s owners=%v", admin, owners)
		}
		stoppedID = owner
	}
	for path, id := range owners {
		if !initialPair.watchers[id] {
			t.Fatalf("unexpected initial watcher %s", id)
		}
		if _, ok := ownedDirectories[path]; ok != (id == stoppedID) {
			t.Fatalf("admin socket disagrees with dirmap for %s", path)
		}
	}

	// Failover control: the first daemon stops and the survivor takes its
	// directories.
	stopTimeout := 5 * time.Second
	if err := daemons[0].Stop(ctx, &stopTimeout); err != nil {
		t.Fatal(err)
	}
	owners = CephFSWaitForMirrorDaemonAssignments(t, ctx, source, sourceFS.FilesystemName, peerID, directories, 1)
	for directory, owner := range owners {
		if owner == stoppedID {
			t.Fatalf("directory %s still belongs to stopped native daemon %s", directory, stoppedID)
		}
	}
	ownerStopped := checkpoint("owner-stopped")
	waitCheckpoints(ownerStopped, owners, "a")
	CephFSWaitForDaemonSnapshots(t, ctx, destinationClient, destinationFS.FilesystemName, "owner-stopped")
	t.Logf("native CephFS mirror owner %s stopped: four directories reassigned to the surviving instance; new snapshots and exact bytes arrived", stoppedID)

	// The service registration and the dirmap owner's filesystem watcher
	// are different RADOS sessions. Admit the sole survivor in both sets
	// before starting a replacement.
	survivor := owners[directories[0]]
	if err := daemons[0].Remove(ctx); err != nil {
		t.Fatal(err)
	}
	if mirror.Container != nil || len(mirror.Daemons()) != 1 {
		t.Fatal("removing initial daemon did not clear its compatibility handle")
	}
	prior := waitMembership("survivor registered with its original watcher", []*cephfsmirror.Daemon{daemons[1]}, func(m redistributionMembership) bool {
		for id := range m.services {
			if !initialPair.services[id] {
				return false
			}
		}
		return len(m.services) == 1 && len(m.watchers) == 1 && m.watchers[survivor] && initialPair.watchers[survivor]
	})
	var survivorService string
	for id := range prior.services {
		survivorService = id
	}
	replacement, err := mirror.AddDaemon(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	if replacement.GetContainerID() == daemons[0].GetContainerID() || mirror.Container != nil {
		t.Fatal("replacement reused the removed process or reassigned the legacy handle")
	}

	var replacementID string
	expectedMembership := waitMembership("replacement registered with a new service and watcher", []*cephfsmirror.Daemon{daemons[1], replacement}, func(m redistributionMembership) bool {
		replacementID = redistributionCandidate(initialPair.watchers, m.watchers, survivor)
		return replacementID != "" && redistributionCandidate(initialPair.services, m.services, survivorService) != ""
	})

	started := time.Now()
	var spread bool
	var distribution []byte
	for {
		sampled := time.Now()
		before, err := sample(daemons[1], replacement)
		if err != nil {
			t.Fatalf("redistribution membership before distribution: %v", err)
		}
		distribution, err = source.Ceph(ctx, "fs", "snapshot", "mirror", "show", "distribution", sourceFS.FilesystemName)
		if err != nil {
			t.Fatalf("mirror distribution: %v", err)
		}
		after, err := sample(daemons[1], replacement)
		if err != nil {
			t.Fatalf("redistribution membership after distribution: %v", err)
		}
		spread, err = judgeRedistribution(distribution, expectedMembership, before, after, survivor, replacementID, len(directories))
		if errors.Is(err, errRedistributionInFlight) && !redistributionWindowElapsed(sampled.Sub(started)) {
			waitRedistributionSample(t, ctx)
			continue
		}
		if err != nil {
			t.Fatalf("redistribution evidence unavailable: %v; distribution: %s", err, distribution)
		}
		if redistributionWindowElapsed(sampled.Sub(started)) {
			break
		}
		waitRedistributionSample(t, ctx)
	}
	t.Logf("CEPHFS_MIRROR_DAEMON_REDISTRIBUTION_RECEIPT elapsed=%s survivor_watcher=%s replacement_watcher=%s services=%v distributed=%t distribution=%s",
		time.Since(started), survivor, replacementID, expectedMembership.services, spread, distribution)
	var symptoms []string
	if spread {
		owners = CephFSWaitForMirrorDaemonAssignments(t, ctx, source, sourceFS.FilesystemName, peerID, directories, 2)
		for path, id := range owners {
			if !expectedMembership.watchers[id] {
				t.Fatalf("unexpected owner %s of %s after redistribution", id, path)
			}
		}
		replacementSnapshots := checkpoint("replacement")
		waitCheckpoints(replacementSnapshots, owners, "")
		CephFSWaitForDaemonSnapshots(t, ctx, destinationClient, destinationFS.FilesystemName, "replacement")
	} else {
		symptoms = append(symptoms, fmt.Sprintf("the MGR kept all directories on the survivor after the replacement joined: %s", distribution))
		for _, message := range managerErrors(t, source) {
			t.Log(message)
		}
	}
	experiment.Report(t, "cephfs_mirror_daemon_redistribution/"+network, image, symptoms)
}

func waitRedistributionSample(t *testing.T, ctx context.Context) {
	t.Helper()
	select {
	case <-ctx.Done():
		t.Fatalf("wait for the redistribution: %v", ctx.Err())
	case <-time.After(time.Second):
	}
}

func sampleRedistributionMembership(ctx context.Context, source *ceph.Container, filesystem, pool string, filesystemID int, peer, sourceID string, daemons []*cephfsmirror.Daemon) (redistributionMembership, error) {
	serviceDump, err := source.Ceph(ctx, "service", "dump", "--format", "json")
	if err != nil {
		return redistributionMembership{}, err
	}
	statusData, err := daemonStatus(ctx, source, filesystem)
	if err != nil {
		return redistributionMembership{}, err
	}
	services, err := redistributionRegisteredServices(serviceDump, statusData, sourceID, filesystem, peer)
	if err != nil {
		return redistributionMembership{}, err
	}
	watchers, err := CephFSOriginalProcessWatchers(ctx, source, pool)
	if err != nil {
		return redistributionMembership{}, err
	}
	sessions := make(map[string][]byte, len(daemons))
	for _, daemon := range daemons {
		data, err := CephFSOriginalProcessExec(ctx, daemon, "ceph", "--admin-daemon",
			"/var/run/ceph/cephfs-mirror.asok", "fs", "mirror", "status", fmt.Sprintf("%s@%d", filesystem, filesystemID))
		if err != nil {
			return redistributionMembership{}, fmt.Errorf("read filesystem session for %s: %w", daemon.DaemonName, err)
		}
		sessions[daemon.DaemonName] = data
	}
	owners, err := redistributionWatchers(watchers, sessions, peer)
	return redistributionMembership{services: services, watchers: owners}, err
}

// managerErrors returns the lines of the source MGR logs that name the
// mirroring module's DirectoryState error.
func managerErrors(t *testing.T, source *ceph.Container) []string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var found []string
	managers, err := source.Managers(ctx)
	if err != nil {
		t.Log(err)
		return nil
	}
	for _, manager := range managers {
		if manager == nil || manager.Container == nil {
			continue
		}
		logs, err := manager.Logs(ctx)
		if err != nil {
			t.Logf("MGR log unavailable: %v", err)
			continue
		}
		scanner := bufio.NewScanner(logs)
		scanner.Buffer(make([]byte, 64<<10), 1<<20)
		for scanner.Scan() {
			if line := scanner.Text(); strings.Contains(line, "'DirectoryState' object is not subscriptable") && len(found) < 3 {
				found = append(found, "MGR log: "+strings.TrimSpace(line))
			}
		}
		if err := logs.Close(); err != nil {
			t.Logf("close MGR log: %v", err)
		}
	}
	return found
}
