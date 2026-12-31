package mirror_daemon_redistribution

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	cephfsmirror "github.com/JSYoo5B/ceph-testcontainers-go/cephfs/mirror"
)

var (
	//go:embed write_snapshots.py
	writeSnapshotsProgram string
	//go:embed read_snapshots.py
	readSnapshotsProgram string
)

// mirror copies the directories of the source filesystem to the destination.
type mirror struct {
	lab                 *harness.Lab
	source, destination site
	// statusNeedsFilesystem is set for 16.2.6, whose "daemon status" command requires the
	// name of the filesystem.
	statusNeedsFilesystem bool
	container             *cephfsmirror.Container
	daemons               map[string]*cephfsmirror.Daemon
	peer                  string
}

// site is one cluster with its filesystem.
type site struct {
	harness.Site
	fs filesystem
}

// newMirror starts a filesystem on each of the two clusters. The mirror has no daemon yet.
func newMirror(lab *harness.Lab) *mirror {
	lab.T.Helper()
	source, destination := lab.On("source"), lab.On("destination")
	if from, to := lab.ExecIn(source.Client, "ceph", "fsid"), lab.ExecIn(destination.Client, "ceph", "fsid"); from == "" || to == "" || from == to {
		lab.T.Fatalf("the source and the destination are not two clusters: FSIDs %q and %q", from, to)
	}
	facts, err := ceph.FactsOf(source.Cluster)
	if err != nil {
		lab.T.Fatal(err)
	}
	pacific := strings.HasPrefix(facts.CephVersion, "16.")
	return &mirror{
		lab: lab, statusNeedsFilesystem: facts.CephVersion == "16.2.6",
		source:      site{source, startFilesystem(lab, source, pacific)},
		destination: site{destination, startFilesystem(lab, destination, pacific)},
		daemons:     map[string]*cephfsmirror.Daemon{},
	}
}

// start mirrors the directories with these daemons. The mirror is removed before the
// clusters.
func (m *mirror) start(names ...string) {
	t := m.lab.T
	t.Helper()
	config := cephfsmirror.Config{
		Source: m.source.Cluster, Destination: m.destination.Cluster,
		SourceFilesystem: m.source.fs.Name, DestinationFilesystem: m.destination.fs.Name,
		Directories: directories, DaemonCount: len(names),
	}
	if m.statusNeedsFilesystem {
		// The library reads the status without the filesystem, so it cannot start the
		// daemons here. The other directories follow when the daemons know their peer.
		config.NoInitialDaemons, config.DaemonCount, config.Directories = true, 0, directories[:1]
	}
	container, err := cephfsmirror.Run(m.lab.Ctx, m.lab.Image, cephfsmirror.WithConfig(config))
	if container != nil {
		m.container = container
		t.Cleanup(m.release)
	}
	if err != nil {
		t.Fatal(err)
	}
	if m.statusNeedsFilesystem {
		for _, name := range names {
			m.addDaemon(name)
		}
	}
	for _, daemon := range container.Daemons() {
		m.daemons[daemon.DaemonName] = daemon
	}
	for _, name := range names {
		if m.daemons[name] == nil || len(m.daemons) != len(names) {
			t.Fatalf("the mirror has the daemons %v, want %v", m.daemons, names)
		}
	}
	peers, err := container.PeerIDs(m.lab.Ctx)
	if err != nil || len(peers) != 1 {
		t.Fatalf("the mirror has the peers %v, want one: %v", peers, err)
	}
	m.peer = peers[0]
	if m.statusNeedsFilesystem {
		m.waitMembers(names...)
		for _, directory := range directories[1:] {
			if err := container.AddDirectory(m.lab.Ctx, directory); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// release removes the mirror. After a failure it first logs the daemons and the source MGR,
// which assigns the directories, before the removal adds to the log of the MGR.
func (m *mirror) release() {
	t := m.lab.T
	harness.ReleaseAfterDiagnostics(t, 2*time.Minute, func(ctx context.Context) {
		for _, daemon := range m.container.Daemons() {
			harness.LogContainer(t, ctx, "cephfs-mirror "+daemon.DaemonName, daemon.Container)
		}
		managers, err := m.source.Cluster.Managers(ctx)
		if err != nil {
			t.Logf("list the source MGRs: %v", err)
		}
		for _, manager := range managers {
			if manager != nil {
				harness.LogContainer(t, ctx, "source mgr."+manager.DaemonName, manager.Container)
			}
		}
	}, func(ctx context.Context) {
		if err := m.container.Terminate(ctx); err != nil {
			t.Errorf("remove the mirror: %v", err)
		}
	})
}

func (m *mirror) addDaemon(name string) {
	m.lab.T.Helper()
	daemon, err := m.container.AddDaemon(m.lab.Ctx, name)
	if err != nil {
		m.lab.T.Fatalf("add daemon %s: %v", name, err)
	}
	m.daemons[name] = daemon
}

func (m *mirror) stopDaemon(name string) {
	m.lab.T.Helper()
	timeout := 5 * time.Second
	if err := m.daemons[name].Stop(m.lab.Ctx, &timeout); err != nil {
		m.lab.T.Fatalf("stop daemon %s: %v", name, err)
	}
}

func (m *mirror) removeDaemon(name string) {
	m.lab.T.Helper()
	if err := m.daemons[name].Remove(m.lab.Ctx); err != nil {
		m.lab.T.Fatalf("remove daemon %s: %v", name, err)
	}
	delete(m.daemons, name)
}

// snapshots are the snapshots with one name, by directory.
type snapshots struct {
	name        string
	byDirectory map[string]writtenSnapshot
}

type writtenSnapshot struct {
	ID uint64 `json:"id"`
	// SHA256 is that of the file in the snapshot.
	SHA256 string `json:"sha256"`
}

// takeSnapshots writes a new content into every directory of the source and takes a snapshot
// of each.
func (m *mirror) takeSnapshots(name string) snapshots {
	m.lab.T.Helper()
	args := append([]string{"python3", "-c", writeSnapshotsProgram, m.source.fs.Name, name}, directories...)
	taken := harness.Decode[map[string]writtenSnapshot](m.lab.T, m.lab.ExecIn(m.source.Client, args...))
	for _, directory := range directories {
		if s := taken[directory]; s.ID == 0 || s.SHA256 == "" {
			m.lab.T.Fatalf("the source has no snapshot %s of %s: %v", name, directory, taken)
		}
	}
	return snapshots{name, taken}
}

// requireDelivered waits until the owner of every directory reports its snapshot, and until
// the destination has the content of the snapshots. The owners are watchers by directory.
func (m *mirror) requireDelivered(taken snapshots, owners map[string]string) {
	m.lab.T.Helper()
	for _, directory := range directories {
		ctx, stop := context.WithTimeout(m.lab.Ctx, 3*time.Minute)
		want := cephfsmirror.Snapshot{ID: taken.byDirectory[directory].ID, Name: taken.name}
		if status, err := m.container.WaitDirectoryReady(ctx, directory); err != nil {
			m.lab.T.Fatalf("the mirror of %s is not ready: %v: %+v", directory, err, status)
		}
		status, err := m.container.WaitSnapshotSynced(ctx, directory, want)
		stop()
		if err != nil || !status.Ready || status.LastSyncedSnapshot == nil || *status.LastSyncedSnapshot != want {
			m.lab.T.Fatalf("the snapshot %+v of %s did not arrive: %v: %+v", want, directory, err, status)
		}
		if status.InstanceID != owners[directory] {
			m.lab.T.Fatalf("the watcher %s delivered %s, and its owner is %s", status.InstanceID, directory, owners[directory])
		}
	}
	m.wait("the destination has the snapshots "+taken.name, func(ctx context.Context) error {
		result, err := m.destination.Cluster.RunNativeCommand(ctx, m.destination.Client, ceph.NativeCommand{
			Argv:    append([]string{"python3", "-c", readSnapshotsProgram, m.destination.fs.Name, taken.name}, directories...),
			Timeout: 3 * time.Minute, MaxStdout: 16 << 10, MaxStderr: 16 << 10, Label: "read the snapshots at the destination",
		})
		if err != nil {
			return err
		}
		if !result.Complete() || result.ExitCode != 0 {
			return fmt.Errorf("exit code %d: %s", result.ExitCode, result.Stderr)
		}
		var found map[string]string
		if err := json.Unmarshal(result.Stdout, &found); err != nil {
			return err
		}
		for _, directory := range directories {
			if want := taken.byDirectory[directory].SHA256; found[directory] != want {
				return fmt.Errorf("the file in the snapshot of %s is %q, want %q", directory, found[directory], want)
			}
		}
		return nil
	})
}

// wait repeats a probe until it has no error, for at most three minutes.
func (m *mirror) wait(condition string, probe func(context.Context) error) {
	m.lab.T.Helper()
	ctx, stop := context.WithTimeout(m.lab.Ctx, 3*time.Minute)
	defer stop()
	for {
		err := probe(ctx)
		if err == nil {
			return
		}
		select {
		case <-ctx.Done():
			m.lab.T.Fatalf("condition not established: %s: %v: %v", condition, ctx.Err(), err)
		case <-time.After(time.Second):
		}
	}
}

// logManagerErrors logs the first errors of the mirroring module that name the cause of the
// defect. They do not decide the result.
func (m *mirror) logManagerErrors() {
	ctx, stop := context.WithTimeout(m.lab.Ctx, 20*time.Second)
	defer stop()
	managers, err := m.source.Cluster.Managers(ctx)
	if err != nil {
		m.lab.T.Logf("list the source MGRs: %v", err)
	}
	found := 0
	for _, manager := range managers {
		if manager == nil || manager.Container == nil {
			continue
		}
		reader, err := manager.Logs(ctx)
		if err != nil {
			m.lab.T.Logf("read the log of mgr.%s: %v", manager.DaemonName, err)
			continue
		}
		logs, err := io.ReadAll(reader)
		_ = reader.Close()
		if err != nil {
			m.lab.T.Logf("read the log of mgr.%s: %v", manager.DaemonName, err)
		}
		for line := range strings.Lines(string(logs)) {
			if found < 3 && strings.Contains(line, "'DirectoryState' object is not subscriptable") {
				m.lab.T.Logf("mgr.%s: %s", manager.DaemonName, strings.TrimSpace(line))
				found++
			}
		}
	}
}
