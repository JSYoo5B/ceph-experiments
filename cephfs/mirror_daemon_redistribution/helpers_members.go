package mirror_daemon_redistribution

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/testcontainers/testcontainers-go"
)

const adminSocket = "/var/run/ceph/cephfs-mirror.asok"

// members are the two identities of the running daemons. A daemon registers as a service of
// the cluster, and with another RADOS session it watches an object of the filesystem. The MGR
// assigns the directories to the watchers.
type members struct {
	services map[string]bool
	// watchers has the watcher of every daemon by its name.
	watchers map[string]string
}

func (m members) equal(other members) bool {
	return maps.Equal(m.services, other.services) && maps.Equal(m.watchers, other.watchers)
}

// waitMembers waits until these daemons, and no others, are registered with the peer.
func (m *mirror) waitMembers(names ...string) members {
	m.lab.T.Helper()
	var found members
	m.wait(fmt.Sprintf("the daemons %v are registered", names), func(ctx context.Context) (err error) {
		if found, err = m.readMembers(ctx, names...); err == nil && len(found.services) != len(names) {
			err = fmt.Errorf("%d services", len(found.services))
		}
		return err
	})
	m.lab.T.Logf("the daemons %v are the services %v and the watchers %v", names, found.services, found.watchers)
	return found
}

// readMembers reads the services and the watchers. It is an error if a watcher does not
// belong to one of these daemons.
func (m *mirror) readMembers(ctx context.Context, names ...string) (members, error) {
	dump, err := m.source.Cluster.Ceph(ctx, "service", "dump", "--format", "json")
	if err != nil {
		return members{}, err
	}
	status, err := m.daemonStatus(ctx)
	if err != nil {
		return members{}, err
	}
	services, err := mirrorServices(dump, status, strings.TrimPrefix(m.container.SourceClientEntity, "client."), m.source.fs.Name, m.peer)
	if err != nil {
		return members{}, err
	}
	client, err := m.source.Cluster.ClientContainer(ctx)
	if err != nil {
		return members{}, err
	}
	list, err := exec(ctx, client, "rados", "--pool", m.source.fs.MetadataPool, "listwatchers", "cephfs_mirror")
	if err != nil {
		return members{}, err
	}
	byAddress, err := parseWatchers(string(list))
	if err != nil {
		return members{}, err
	}
	sessions := map[string][]byte{}
	for _, name := range names {
		if sessions[name], err = exec(ctx, m.daemons[name], "ceph", "--admin-daemon", adminSocket, "fs", "mirror", "status", m.filesystemWithID()); err != nil {
			return members{}, fmt.Errorf("daemon %s: %w", name, err)
		}
	}
	watchers, err := watchersOfDaemons(byAddress, sessions, m.peer)
	return members{services, watchers}, err
}

// filesystemWithID is the name of the source filesystem for the admin socket of a daemon.
func (m *mirror) filesystemWithID() string {
	return fmt.Sprintf("%s@%d", m.source.fs.Name, m.source.fs.ID)
}

func (m *mirror) daemonStatus(ctx context.Context) ([]byte, error) {
	args := []string{"fs", "snapshot", "mirror", "daemon", "status"}
	if m.statusNeedsFilesystem {
		args = append(args, m.source.fs.Name)
	}
	return m.source.Cluster.Ceph(ctx, args...)
}

func exec(ctx context.Context, ctr testcontainers.Container, args ...string) ([]byte, error) {
	code, out, err := harness.ExecCombined(ctx, ctr, args...)
	if err == nil && code != 0 {
		err = fmt.Errorf("%s: exit code %d: %s", args[0], code, out)
	}
	return out, err
}

// requireReplaced requires that daemon b kept its service and its watcher from the pair, and
// that daemon a has new ones.
func requireReplaced(t *testing.T, pair, alone, joined members) {
	t.Helper()
	newServices := 0
	for service := range joined.services {
		if !pair.services[service] {
			newServices++
		}
	}
	for service := range alone.services {
		if !pair.services[service] || !joined.services[service] {
			t.Fatalf("condition not established: the service %s of daemon b is not in %v and %v", service, pair, joined)
		}
	}
	b := pair.watchers["b"]
	if alone.watchers["b"] != b || joined.watchers["b"] != b {
		t.Fatalf("condition not established: the watcher of daemon b changed: %v, %v, %v", pair, alone, joined)
	}
	if a := joined.watchers["a"]; newServices != 1 || a == b || a == pair.watchers["a"] {
		t.Fatalf("condition not established: the new daemon has no service and watcher of its own: before %v, now %v", pair, joined)
	}
}

// waitOwners waits until exactly these daemons hold all directories. It returns the watcher
// that owns each directory.
func (m *mirror) waitOwners(known members, names ...string) map[string]string {
	m.lab.T.Helper()
	var owners map[string]string
	m.wait(fmt.Sprintf("the daemons %v hold all directories", names), func(ctx context.Context) error {
		held, err := m.readDistribution(ctx)
		if err != nil {
			return err
		}
		if len(held) != len(names) {
			return fmt.Errorf("the MGR lists %v", held)
		}
		for _, name := range names {
			if held[known.watchers[name]] == 0 {
				return fmt.Errorf("daemon %s holds no directory: %v", name, held)
			}
		}
		owners = map[string]string{}
		for _, directory := range directories {
			data, err := m.source.Cluster.Ceph(ctx, "fs", "snapshot", "mirror", "dirmap", m.source.fs.Name, directory)
			if err != nil {
				return err
			}
			var mapping struct {
				State      string `json:"state"`
				InstanceID string `json:"instance_id"`
			}
			if err := json.Unmarshal(data, &mapping); err != nil {
				return err
			}
			if _, listed := held[mapping.InstanceID]; mapping.State != "mapped" || !listed {
				return fmt.Errorf("%s has no current owner: %s", directory, data)
			}
			owners[directory] = mapping.InstanceID
			held[mapping.InstanceID]--
		}
		for watcher, left := range held {
			if left != 0 {
				return fmt.Errorf("the owners of the directories disagree with the distribution about %s: %v", watcher, owners)
			}
		}
		status, err := m.daemonStatus(ctx)
		if err != nil {
			return err
		}
		// The status can still have a service that stopped a moment ago.
		services, err := registeredWithPeer(status, m.source.fs.Name, m.peer)
		if err == nil && len(services) < len(names) {
			err = fmt.Errorf("only %d services are registered with the peer", len(services))
		}
		return err
	})
	m.lab.T.Logf("the daemons %v hold all directories: %v", names, owners)
	return owners
}

// requireReportsOwnDirectories requires that a daemon itself reports the directories that the
// MGR has assigned to it.
func (m *mirror) requireReportsOwnDirectories(name string, known members, owners map[string]string) {
	m.lab.T.Helper()
	data := m.lab.ExecIn(m.daemons[name], "ceph", "--admin-daemon", adminSocket, "fs", "mirror", "peer", "status", m.filesystemWithID(), m.peer)
	reported, err := reportedDirectories([]byte(data), m.peer)
	if err != nil {
		m.lab.T.Fatal(err)
	}
	for directory, owner := range owners {
		if reported[directory] != (owner == known.watchers[name]) {
			m.lab.T.Fatalf("daemon %s reports the directories %v, and the owners are %v", name, reported, owners)
		}
		delete(reported, directory)
	}
	if len(reported) != 0 {
		m.lab.T.Fatalf("daemon %s reports the unknown directories %v", name, reported)
	}
}

// watchDistribution reads the distribution every second for the duration, and then once more.
// It returns how many directories each daemon holds in the last one. The daemons must stay
// the same all the time.
func (m *mirror) watchDistribution(joined members, duration time.Duration) map[string]int {
	m.lab.T.Helper()
	for started := time.Now(); ; sleep(m.lab, m.lab.Ctx) {
		last := time.Since(started) >= duration
		m.requireMembers(joined)
		byWatcher, err := m.readDistribution(m.lab.Ctx)
		if err != nil {
			m.lab.T.Fatal(err)
		}
		m.requireMembers(joined)

		held, total := map[string]int{}, 0
		for name, watcher := range joined.watchers {
			count, listed := byWatcher[watcher]
			if !listed || len(byWatcher) != len(joined.watchers) {
				m.lab.T.Fatalf("the MGR lists %v, and the daemons are %v", byWatcher, joined.watchers)
			}
			held[name] = count
			total += count
		}
		// While the MGR moves a directory, no daemon has it.
		if total > len(directories) || total == len(directories) && held["b"] == 0 {
			m.lab.T.Fatalf("the daemons hold %v of the %d directories", held, len(directories))
		}
		if last {
			m.lab.T.Logf("the daemons hold %v after %s", held, time.Since(started).Round(time.Second))
			return held
		}
	}
}

func (m *mirror) requireMembers(want members) {
	m.lab.T.Helper()
	got, err := m.readMembers(m.lab.Ctx, "a", "b")
	if err != nil || !got.equal(want) {
		m.lab.T.Fatalf("the daemons are %v, want %v: %v", got, want, err)
	}
}

func (m *mirror) readDistribution(ctx context.Context) (map[string]int, error) {
	data, err := m.source.Cluster.Ceph(ctx, "fs", "snapshot", "mirror", "show", "distribution", m.source.fs.Name)
	if err != nil {
		return nil, err
	}
	return parseDistribution(data)
}

// parseDistribution returns the number of directories by watcher.
func parseDistribution(data []byte) (map[string]int, error) {
	var distribution struct {
		Mapping map[string]string `json:"mapping"`
	}
	if err := json.Unmarshal(data, &distribution); err != nil {
		return nil, err
	}
	if distribution.Mapping == nil {
		return nil, fmt.Errorf("the distribution has no mapping: %s", data)
	}
	held := map[string]int{}
	for watcher, text := range distribution.Mapping {
		count, err := strconv.Atoi(strings.TrimSuffix(text, " directories"))
		if watcher == "" || err != nil || count < 0 || text != fmt.Sprintf("%d directories", count) {
			return nil, fmt.Errorf("the watcher %q holds %q", watcher, text)
		}
		held[watcher] = count
	}
	return held, nil
}

// parseWatchers returns the watcher IDs by address from the output of "rados listwatchers".
func parseWatchers(output string) (map[string]string, error) {
	byAddress, ids := map[string]string{}, map[string]bool{}
	for line := range strings.Lines(strings.TrimSpace(output)) {
		fields := strings.Fields(line)
		if len(fields) != 3 || !strings.HasPrefix(fields[2], "cookie=") {
			return nil, fmt.Errorf("not a watcher: %q", line)
		}
		address, isWatcher := strings.CutPrefix(fields[0], "watcher=")
		id, isClient := strings.CutPrefix(fields[1], "client.")
		if number, err := strconv.ParseUint(id, 10, 64); !isWatcher || !isClient || err != nil || number == 0 || address == "" {
			return nil, fmt.Errorf("not a watcher: %q", line)
		}
		if byAddress[address] != "" || ids[id] {
			return nil, fmt.Errorf("two watchers have the same ID or address: %q", output)
		}
		byAddress[address], ids[id] = id, true
	}
	return byAddress, nil
}

// watchersOfDaemons returns the watcher of every daemon. The sessions are what the daemons
// report about the filesystem. Every watcher must belong to one of them.
func watchersOfDaemons(byAddress map[string]string, sessions map[string][]byte, peer string) (map[string]string, error) {
	watchers, used := map[string]string{}, map[string]bool{}
	for name, data := range sessions {
		var session struct {
			Address string               `json:"rados_inst"`
			Peers   map[string]*struct{} `json:"peers"`
		}
		if err := json.Unmarshal(data, &session); err != nil {
			return nil, fmt.Errorf("daemon %s: %w", name, err)
		}
		if session.Peers[peer] == nil {
			return nil, fmt.Errorf("daemon %s does not know the peer %s", name, peer)
		}
		id := byAddress[session.Address]
		if id == "" || used[id] {
			return nil, fmt.Errorf("daemon %s has no watcher of its own at %q", name, session.Address)
		}
		watchers[name], used[id] = id, true
	}
	if len(watchers) != len(byAddress) {
		return nil, fmt.Errorf("the filesystem has %d watchers, and the daemons have %d", len(byAddress), len(watchers))
	}
	return watchers, nil
}

// mirrorServices returns the services of the mirror, which are those that use its client. All
// of them must be registered with the peer, and no other service may be.
func mirrorServices(serviceDump, daemonStatus []byte, client, filesystem, peer string) (map[string]bool, error) {
	var dump struct {
		Services map[string]struct {
			// The entry "summary" is not a daemon but a string.
			Daemons map[string]json.RawMessage `json:"daemons"`
		} `json:"services"`
	}
	if err := json.Unmarshal(serviceDump, &dump); err != nil {
		return nil, fmt.Errorf("service dump: %w", err)
	}
	registered, err := registeredWithPeer(daemonStatus, filesystem, peer)
	if err != nil {
		return nil, err
	}
	own := 0
	for id, data := range dump.Services["cephfs-mirror"].Daemons {
		if number, err := strconv.ParseUint(id, 10, 64); err != nil || number == 0 {
			continue
		}
		var daemon struct {
			Metadata map[string]string `json:"metadata"`
		}
		if err := json.Unmarshal(data, &daemon); err != nil {
			return nil, fmt.Errorf("service %s: %w", id, err)
		}
		if daemon.Metadata["id"] != client {
			continue
		}
		if !registered[id] {
			return nil, fmt.Errorf("service %s is not registered with the peer %s", id, peer)
		}
		own++
	}
	if own != len(registered) {
		return nil, fmt.Errorf("%d services are registered with the peer, and the mirror has %d", len(registered), own)
	}
	return registered, nil
}

// registeredWithPeer returns the IDs of the services that report the peer for the filesystem.
func registeredWithPeer(daemonStatus []byte, filesystem, peer string) (map[string]bool, error) {
	var services []struct {
		ID          uint64 `json:"daemon_id"`
		Filesystems []struct {
			Name  string `json:"name"`
			Peers []struct {
				UUID string `json:"uuid"`
			} `json:"peers"`
		} `json:"filesystems"`
	}
	if err := json.Unmarshal(daemonStatus, &services); err != nil {
		return nil, fmt.Errorf("daemon status: %w", err)
	}
	registered := map[string]bool{}
	for _, service := range services {
		if service.ID == 0 {
			return nil, errors.New("daemon status: a service has no ID")
		}
		id := strconv.FormatUint(service.ID, 10)
		for _, fs := range service.Filesystems {
			for _, p := range fs.Peers {
				if fs.Name != filesystem || p.UUID != peer {
					continue
				}
				if registered[id] {
					return nil, fmt.Errorf("daemon status: service %s has the peer twice", id)
				}
				registered[id] = true
			}
		}
	}
	return registered, nil
}

// reportedDirectories returns the directories in the "peer status" of a daemon. Squid and
// Tentacle print an object with an entry for each. Umbrella nests them as
// {"metrics": {directory: {"peer": {peer: entry}}}}.
func reportedDirectories(data []byte, peer string) (map[string]bool, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil || top == nil {
		return nil, fmt.Errorf("the peer status is not an object: %s", data)
	}
	reported := map[string]bool{}
	metrics, nested := top["metrics"]
	if !nested {
		for directory := range top {
			reported[directory] = true
		}
		return reported, nil
	}
	var entries map[string]struct {
		Peer map[string]json.RawMessage `json:"peer"`
	}
	if err := json.Unmarshal(metrics, &entries); err != nil || entries == nil || len(top) != 1 {
		return nil, fmt.Errorf("the peer status has another form: %s", data)
	}
	for directory, entry := range entries {
		if _, ok := entry.Peer[peer]; !ok || len(entry.Peer) != 1 {
			return nil, fmt.Errorf("the peer status of %s is not only about %s: %s", directory, peer, data)
		}
		reported[directory] = true
	}
	return reported, nil
}
