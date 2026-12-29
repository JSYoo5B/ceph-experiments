package mirror_daemon_redistribution_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	ceph "github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	cephfsmirror "github.com/JSYoo5B/ceph-testcontainers-go/cephfs/mirror"
)

// mirrorDirectories are the directories that daemons.py fills and the mirror
// distributes.
var mirrorDirectories = []string{"/daemon-a", "/daemon-b", "/daemon-c", "/daemon-d"}

func TestHostNetworkCephFSMirrorDaemonTopology(t *testing.T) {
	testDaemonRedistribution(t, "host")
}

func TestMultiClusterCephFSMirrorDaemonTopology(t *testing.T) {
	testDaemonRedistribution(t, "bridge")
}

// testDaemonRedistribution reports whether the MGR leaves a mirror daemon that
// joins without any directory.
func testDaemonRedistribution(t *testing.T, network string) {
	// Given a mirror of four directories between two clusters. Both of its
	// daemons delivered snapshots, then one was removed and the survivor took
	// over all directories.
	lab := harness.Start(t, harness.OnNetwork(network))
	c := newRedistributionCase(t, lab)
	initial := c.checkpoint(t, "initial")
	pair := c.startMirrorPair(t)
	first := c.requirePairDelivers(t, pair, initial)
	survivor := c.failOver(t, pair, first)

	// When a new daemon joins, and the MGR has a minute more than its
	// throttle of five minutes to move directories to it.
	joined := c.joinReplacement(t, pair, survivor)
	last := c.observeWindow(t, joined)

	// Then an affected MGR keeps all directories on the survivor. Another one
	// spreads them, and both daemons deliver new snapshots.
	c.requireSpreadDelivers(t, last)
	lab.Report(judgeRedistribution(last))
}

// redistributionCase is the source and the destination with the mirror between
// them.
type redistributionCase struct {
	lab                 *harness.Lab
	source, destination mirrorSite
	// scopedStatus is set for Pacific 16.2.6, whose daemon status requires
	// the filesystem argument.
	scopedStatus bool
	mirror       *cephfsmirror.Container
	peerID       string
	expected     cephfsmirror.DirectoryStatus
}

// mirrorSite is one cluster with its filesystem.
type mirrorSite struct {
	harness.Site
	filesystem
}

// newRedistributionCase requires two independent clusters and starts one
// filesystem on each.
func newRedistributionCase(t *testing.T, lab *harness.Lab) *redistributionCase {
	t.Helper()
	source, destination := lab.On("source"), lab.On("destination")
	fsids := []string{lab.ExecIn(source.Client, "ceph", "fsid"), lab.ExecIn(destination.Client, "ceph", "fsid")}
	if fsids[0] == "" || fsids[1] == "" || fsids[0] == fsids[1] {
		t.Fatalf("source and destination are not independent Ceph clusters: FSIDs %v", fsids)
	}
	facts, err := ceph.FactsOf(source.Cluster)
	if err != nil {
		t.Fatal(err)
	}
	pacific := strings.HasPrefix(facts.CephVersion, "16.")
	c := &redistributionCase{lab: lab, scopedStatus: facts.CephVersion == "16.2.6"}
	c.source = mirrorSite{source, startFilesystem(t, lab.Ctx, source.Cluster, lab.Image, pacific)}
	c.destination = mirrorSite{destination, startFilesystem(t, lab.Ctx, destination.Cluster, lab.Image, pacific)}
	c.expected = cephfsmirror.DirectoryStatus{
		SourceFilesystem: c.source.FilesystemName, DestinationFilesystem: c.destination.FilesystemName,
		SourceFilesystemID: c.source.ID, DestinationFilesystemID: c.destination.ID,
	}
	return c
}

// checkpoint writes new bytes into every directory of the source, takes the
// snapshot name of each and returns the snapshots by directory.
func (c *redistributionCase) checkpoint(t *testing.T, name string) map[string]cephfsmirror.Snapshot {
	t.Helper()
	c.lab.ExecIn(c.source.Client, "python3", "-c", CephFSMirrorDaemonScript, c.source.FilesystemName, "checkpoint", name)
	checkpoints := make(map[string]cephfsmirror.Snapshot, len(mirrorDirectories))
	for _, directory := range mirrorDirectories {
		checkpoints[directory] = CephFSReadSourceSnapshot(t, c.lab.Ctx, c.source.Client, c.source.FilesystemName, directory, name)
	}
	return checkpoints
}

// mirrorPair is the first two daemons with their registrations.
type mirrorPair struct {
	daemons []*cephfsmirror.Daemon
	redistributionMembership
}

// startMirrorPair starts the mirror with the daemons a and b, waits until both
// registered with the one peer and removes the mirror before the clusters.
func (c *redistributionCase) startMirrorPair(t *testing.T) mirrorPair {
	t.Helper()
	config := cephfsmirror.Config{
		Source: c.source.Cluster, Destination: c.destination.Cluster,
		SourceFilesystem: c.source.FilesystemName, DestinationFilesystem: c.destination.FilesystemName,
		Directories: mirrorDirectories, DaemonCount: 2,
	}
	// Pacific 16.2.6 daemon status requires the filesystem argument. Bootstrap one
	// policy, then start both daemons explicitly and check peer discovery
	// before admitting the other paths.
	if c.scopedStatus {
		config.NoInitialDaemons, config.DaemonCount, config.Directories = true, 0, mirrorDirectories[:1]
	}
	mirror, err := cephfsmirror.Run(c.lab.Ctx, c.lab.Image, cephfsmirror.WithConfig(config))
	if mirror != nil {
		t.Cleanup(func() { c.releaseMirror(t, mirror) })
	}
	if err != nil {
		t.Fatal(err)
	}
	c.mirror = mirror
	if c.scopedStatus {
		for _, name := range []string{"a", "b"} {
			if _, err := mirror.AddDaemon(c.lab.Ctx, name); err != nil {
				t.Fatal(err)
			}
		}
	}
	daemons := mirror.Daemons()
	if len(daemons) != 2 || daemons[0].DaemonName != "a" || daemons[1].DaemonName != "b" || mirror.Container != daemons[0] {
		t.Fatalf("initial two-daemon inventory: %+v", daemons)
	}
	peers, err := mirror.PeerIDs(c.lab.Ctx)
	if err != nil || len(peers) != 1 {
		t.Fatalf("shared mirror peer policy: peers=%v error=%v", peers, err)
	}
	c.peerID, c.expected.PeerID = peers[0], peers[0]
	pair := mirrorPair{daemons, c.waitMembership(t, "initial pair registered", daemons, func(m redistributionMembership) bool { return len(m.services) == 2 && len(m.watchers) == 2 })}
	if c.scopedStatus {
		for _, dir := range mirrorDirectories[1:] {
			if err := mirror.AddDirectory(c.lab.Ctx, dir); err != nil {
				t.Fatal(err)
			}
		}
	}
	return pair
}

// releaseMirror terminates the mirror, after a failure with the logs of its
// daemons and of the source MGR first.
func (c *redistributionCase) releaseMirror(t *testing.T, mirror *cephfsmirror.Container) {
	harness.ReleaseAfterDiagnostics(t, 2*time.Minute, func(ctx context.Context) {
		for _, daemon := range mirror.Daemons() {
			harness.LogContainer(t, ctx, "cephfs-mirror "+daemon.DaemonName, daemon.Container)
		}
		// The source MGR assigns the directories. Read it before
		// the termination of the mirror adds to its log.
		managers, err := c.source.Cluster.Managers(ctx)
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
}

// requirePairDelivers is the control before the failover: the snapshots
// arrive, and the admin socket of the first daemon agrees with the MGR map. It
// returns the watcher of the first daemon.
func (c *redistributionCase) requirePairDelivers(t *testing.T, pair mirrorPair, initial map[string]cephfsmirror.Snapshot) string {
	t.Helper()
	owners := c.waitOwners(t, 2)
	c.requireDelivered(t, "initial", initial, owners, "")
	admin := c.lab.ExecIn(pair.daemons[0], "ceph", "--admin-daemon", "/var/run/ceph/cephfs-mirror.asok", "fs", "mirror", "peer", "status", fmt.Sprintf("%s@%d", c.source.FilesystemName, c.source.ID), c.peerID)
	ownedDirectories, err := CephFSPeerStatusDirectories([]byte(admin), c.peerID)
	if err != nil || len(ownedDirectories) == 0 {
		t.Fatalf("first daemon owns no native directories: data=%s error=%v", admin, err)
	}
	first := ""
	for directory := range ownedDirectories {
		owner := owners[directory]
		if owner == "" || (first != "" && owner != first) {
			t.Fatalf("admin directory assignments disagree with native MGR map: admin=%s owners=%v", admin, owners)
		}
		first = owner
	}
	for path, id := range owners {
		if !pair.watchers[id] {
			t.Fatalf("unexpected initial watcher %s", id)
		}
		if _, ok := ownedDirectories[path]; ok != (id == first) {
			t.Fatalf("admin socket disagrees with dirmap for %s", path)
		}
	}
	return first
}

// soleSurvivor is the daemon that holds all directories, by its identity in
// each of the two sets.
type soleSurvivor struct {
	daemon           *cephfsmirror.Daemon
	watcher, service string
}

// failOver is the failover control: the first daemon, whose watcher is first,
// stops, and the survivor takes its directories and delivers new snapshots.
// Then the stopped daemon is removed.
func (c *redistributionCase) failOver(t *testing.T, pair mirrorPair, first string) soleSurvivor {
	t.Helper()
	stopTimeout := 5 * time.Second
	if err := pair.daemons[0].Stop(c.lab.Ctx, &stopTimeout); err != nil {
		t.Fatal(err)
	}
	owners := c.waitOwners(t, 1)
	for directory, owner := range owners {
		if owner == first {
			t.Fatalf("directory %s still belongs to stopped native daemon %s", directory, first)
		}
	}
	c.requireDelivered(t, "owner-stopped", c.checkpoint(t, "owner-stopped"), owners, "a")
	t.Logf("native CephFS mirror owner %s stopped: four directories reassigned to the surviving instance; new snapshots and exact bytes arrived", first)

	// The service registration and the dirmap owner's filesystem watcher
	// are different RADOS sessions. Admit the sole survivor in both sets
	// before starting a replacement.
	survivor := soleSurvivor{daemon: pair.daemons[1], watcher: owners[mirrorDirectories[0]]}
	if err := pair.daemons[0].Remove(c.lab.Ctx); err != nil {
		t.Fatal(err)
	}
	if c.mirror.Container != nil || len(c.mirror.Daemons()) != 1 {
		t.Fatal("removing initial daemon did not clear its compatibility handle")
	}
	alone := c.waitMembership(t, "survivor registered with its original watcher", []*cephfsmirror.Daemon{survivor.daemon}, func(m redistributionMembership) bool {
		for id := range m.services {
			if !pair.services[id] {
				return false
			}
		}
		return len(m.services) == 1 && len(m.watchers) == 1 && m.watchers[survivor.watcher] && pair.watchers[survivor.watcher]
	})
	for id := range alone.services {
		survivor.service = id
	}
	return survivor
}

// joinedPair is the survivor and the replacement with the membership that must
// hold for the whole window.
type joinedPair struct {
	daemons               []*cephfsmirror.Daemon
	admitted              redistributionMembership
	survivor, replacement string
}

// joinReplacement adds a new daemon under the name of the removed one and
// waits until it registered with a service and a watcher of its own.
func (c *redistributionCase) joinReplacement(t *testing.T, pair mirrorPair, survivor soleSurvivor) joinedPair {
	t.Helper()
	replacement, err := c.mirror.AddDaemon(c.lab.Ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	if replacement.GetContainerID() == pair.daemons[0].GetContainerID() || c.mirror.Container != nil {
		t.Fatal("replacement reused the removed process or reassigned the legacy handle")
	}
	joined := joinedPair{daemons: []*cephfsmirror.Daemon{survivor.daemon, replacement}, survivor: survivor.watcher}
	joined.admitted = c.waitMembership(t, "replacement registered with a new service and watcher", joined.daemons, func(m redistributionMembership) bool {
		joined.replacement = redistributionCandidate(pair.watchers, m.watchers, survivor.watcher)
		return joined.replacement != "" && redistributionCandidate(pair.services, m.services, survivor.service) != ""
	})
	return joined
}

// observeWindow samples the distribution until the window has elapsed and
// returns the final sample. Every sample must be usable, except that
// directories may be under way while the window is open.
func (c *redistributionCase) observeWindow(t *testing.T, joined joinedPair) redistributionSample {
	t.Helper()
	for started := time.Now(); ; waitRedistributionSample(t, c.lab.Ctx) {
		elapsed := time.Since(started)
		got := redistributionSample{Admitted: joined.admitted, Survivor: joined.survivor, Replacement: joined.replacement, Directories: len(mirrorDirectories)}
		var err error
		if got.Before, err = c.membership(joined.daemons); err != nil {
			t.Fatalf("redistribution membership before distribution: %v", err)
		}
		if got.Distribution, err = c.source.Cluster.Ceph(c.lab.Ctx, "fs", "snapshot", "mirror", "show", "distribution", c.source.FilesystemName); err != nil {
			t.Fatalf("mirror distribution: %v", err)
		}
		if got.After, err = c.membership(joined.daemons); err != nil {
			t.Fatalf("redistribution membership after distribution: %v", err)
		}
		symptoms, err := judgeRedistribution(got)
		if errors.Is(err, errRedistributionInFlight) && !redistributionWindowElapsed(elapsed) {
			continue
		}
		if err != nil {
			t.Fatalf("redistribution evidence unavailable: %v; distribution: %s", err, got.Distribution)
		}
		if redistributionWindowElapsed(elapsed) {
			t.Logf("CEPHFS_MIRROR_DAEMON_REDISTRIBUTION_RECEIPT elapsed=%s survivor_watcher=%s replacement_watcher=%s services=%v distributed=%t distribution=%s",
				time.Since(started), joined.survivor, joined.replacement, joined.admitted.services, len(symptoms) == 0, got.Distribution)
			return got
		}
	}
}

// requireSpreadDelivers requires new snapshots through both daemons if the
// directories are spread. Otherwise it logs what the MGR says about it.
func (c *redistributionCase) requireSpreadDelivers(t *testing.T, last redistributionSample) {
	t.Helper()
	symptoms, err := judgeRedistribution(last)
	if err != nil {
		t.Fatal(err)
	}
	if len(symptoms) != 0 {
		for _, message := range managerErrors(t, c.source.Cluster) {
			t.Log(message)
		}
		return
	}
	owners := c.waitOwners(t, 2)
	for path, id := range owners {
		if !last.Admitted.watchers[id] {
			t.Fatalf("unexpected owner %s of %s after redistribution", id, path)
		}
	}
	c.requireDelivered(t, "replacement", c.checkpoint(t, "replacement"), owners, "")
}

// waitOwners waits until count daemons hold all directories and returns the
// watcher that owns each directory.
func (c *redistributionCase) waitOwners(t *testing.T, count int) map[string]string {
	t.Helper()
	return CephFSWaitForMirrorDaemonAssignments(t, c.lab.Ctx, c.source.Cluster, c.source.FilesystemName, c.peerID, mirrorDirectories, count)
}

// requireDelivered waits until the mirror reports the snapshots name, each
// through the owner of its directory, and the destination has their exact
// bytes. If a member is stopped, its problem must stay visible in the status.
func (c *redistributionCase) requireDelivered(t *testing.T, name string, checkpoints map[string]cephfsmirror.Snapshot, owners map[string]string, stoppedMember string) {
	t.Helper()
	for _, directory := range mirrorDirectories {
		status := CephFSWaitObservedSnapshot(t, c.lab.Ctx, c.mirror, c.source.Client, c.expected, directory, checkpoints[directory])
		if status.InstanceID != owners[directory] {
			t.Fatalf("public CephFS directory owner disagrees with independent native dirmap: directory=%s status=%+v owners=%v", directory, status, owners)
		}
		if stoppedMember != "" {
			if status.DaemonName == stoppedMember || status.DaemonProblems[stoppedMember] == "" {
				t.Fatalf("public CephFS checkpoint lost unrelated stopped member: directory=%s status=%+v", directory, status)
			}
			observed, observationErr := c.mirror.DirectoryStatus(c.lab.Ctx, directory)
			if observationErr == nil || !observed.Ready || observed.DaemonProblems[stoppedMember] == "" || observed.DaemonName == stoppedMember || observed.InstanceID != owners[directory] {
				t.Fatalf("CephFS partial member status did not retain live selected owner and stopped member problem: status=%+v error=%v", observed, observationErr)
			}
			CephFSAssertObservedIdentity(t, observed, c.expected, directory)
		}
	}
	CephFSWaitForDaemonSnapshots(t, c.lab.Ctx, c.destination.Client, c.destination.FilesystemName, name)
}

// waitMembership waits, at most three minutes, until the membership of the
// owned daemons is readable and accepted.
func (c *redistributionCase) waitMembership(t *testing.T, condition string, owned []*cephfsmirror.Daemon, accept func(redistributionMembership) bool) redistributionMembership {
	t.Helper()
	deadline := time.Now().Add(3 * time.Minute)
	for {
		member, err := c.membership(owned)
		if err == nil && accept(member) {
			return member
		}
		if time.Now().After(deadline) {
			t.Fatalf("condition not established: %s; last membership %+v: %v", condition, member, err)
		}
		waitRedistributionSample(t, c.lab.Ctx)
	}
}

func waitRedistributionSample(t *testing.T, ctx context.Context) {
	t.Helper()
	select {
	case <-ctx.Done():
		t.Fatalf("wait for the redistribution: %v", ctx.Err())
	case <-time.After(time.Second):
	}
}

// membership reads the service registrations and the filesystem watchers, which
// must be those of daemons.
func (c *redistributionCase) membership(daemons []*cephfsmirror.Daemon) (redistributionMembership, error) {
	ctx, source, filesystem := c.lab.Ctx, c.source.Cluster, c.source.FilesystemName
	serviceDump, err := source.Ceph(ctx, "service", "dump", "--format", "json")
	if err != nil {
		return redistributionMembership{}, err
	}
	statusData, err := daemonStatus(ctx, source, filesystem)
	if err != nil {
		return redistributionMembership{}, err
	}
	services, err := redistributionRegisteredServices(serviceDump, statusData, strings.TrimPrefix(c.mirror.SourceClientEntity, "client."), filesystem, c.peerID)
	if err != nil {
		return redistributionMembership{}, err
	}
	watchers, err := CephFSOriginalProcessWatchers(ctx, source, c.source.MetadataPool)
	if err != nil {
		return redistributionMembership{}, err
	}
	sessions := make(map[string][]byte, len(daemons))
	for _, daemon := range daemons {
		data, err := CephFSOriginalProcessExec(ctx, daemon, "ceph", "--admin-daemon",
			"/var/run/ceph/cephfs-mirror.asok", "fs", "mirror", "status", fmt.Sprintf("%s@%d", filesystem, c.source.ID))
		if err != nil {
			return redistributionMembership{}, fmt.Errorf("read filesystem session for %s: %w", daemon.DaemonName, err)
		}
		sessions[daemon.DaemonName] = data
	}
	owners, err := redistributionWatchers(watchers, sessions, c.peerID)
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
