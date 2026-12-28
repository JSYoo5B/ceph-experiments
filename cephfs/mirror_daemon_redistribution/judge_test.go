package mirror_daemon_redistribution_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"
)

// Allow one minute beyond the MGR's 300-second throttle.
func redistributionWindowElapsed(elapsed time.Duration) bool {
	return elapsed >= 6*time.Minute
}

// redistributionMembership keeps service registrations and filesystem
// watchers in their own identity spaces.
type redistributionMembership struct {
	services, watchers map[string]bool
}

func redistributionWatchers(watchers map[string]string, daemonStatus map[string][]byte, peer string) (map[string]bool, error) {
	byAddress := make(map[string]string, len(watchers))
	for id, address := range watchers {
		if address == "" || id == "" || byAddress[address] != "" {
			return nil, fmt.Errorf("filesystem watcher address is missing or ambiguous")
		}
		byAddress[address] = id
	}
	owned := make(map[string]bool, len(daemonStatus))
	for daemon, raw := range daemonStatus {
		var status struct {
			Address string               `json:"rados_inst"`
			Peers   map[string]*struct{} `json:"peers"`
		}
		if err := decode(raw, &status); err != nil {
			return nil, fmt.Errorf("decode filesystem session for %s: %w", daemon, err)
		}
		if status.Peers[peer] == nil {
			return nil, fmt.Errorf("%s has not discovered peer %s", daemon, peer)
		}
		id := byAddress[status.Address]
		if id == "" || owned[id] {
			return nil, fmt.Errorf("%s filesystem session does not identify a distinct watcher", daemon)
		}
		owned[id] = true
	}
	if len(owned) != len(watchers) {
		return nil, fmt.Errorf("filesystem lists %d watchers and %d belong to the sampled daemons", len(watchers), len(owned))
	}
	return owned, nil
}

func redistributionRegisteredServices(serviceDump, daemonStatus []byte, sourceID, filesystem, peer string) (map[string]bool, error) {
	var dump struct {
		Services map[string]struct {
			Daemons map[string]json.RawMessage `json:"daemons"`
		} `json:"services"`
	}
	if err := decode(serviceDump, &dump); err != nil {
		return nil, fmt.Errorf("decode service dump: %w", err)
	}
	owned := make(map[uint64]bool)
	for id, raw := range dump.Services["cephfs-mirror"].Daemons {
		gid, err := strconv.ParseUint(id, 10, 64)
		if err != nil || gid == 0 {
			continue
		}
		var daemon struct {
			Metadata map[string]string `json:"metadata"`
		}
		if err := json.Unmarshal(raw, &daemon); err != nil {
			return nil, fmt.Errorf("decode mirror service %s: %w", id, err)
		}
		if daemon.Metadata["id"] == sourceID {
			owned[gid] = true
		}
	}
	registered, err := registeredWithPeer(daemonStatus, filesystem, peer)
	if err != nil {
		return nil, err
	}
	for gid := range owned {
		if !registered[strconv.FormatUint(gid, 10)] {
			return nil, fmt.Errorf("service %d has not registered peer %s", gid, peer)
		}
	}
	if len(registered) != len(owned) {
		return nil, fmt.Errorf("peer %s has %d registrations for %d owned services", peer, len(registered), len(owned))
	}
	return registered, nil
}

func registeredWithPeer(daemonStatus []byte, filesystem, peer string) (map[string]bool, error) {
	var statuses []struct {
		DaemonID    uint64 `json:"daemon_id"`
		Filesystems []struct {
			Name  string `json:"name"`
			Peers []struct {
				UUID string `json:"uuid"`
			} `json:"peers"`
		} `json:"filesystems"`
	}
	if err := decode(daemonStatus, &statuses); err != nil {
		return nil, fmt.Errorf("decode daemon status: %w", err)
	}
	registered := make(map[string]bool)
	for _, status := range statuses {
		if status.DaemonID == 0 {
			return nil, errors.New("invalid daemon ID")
		}
		for _, fs := range status.Filesystems {
			if fs.Name != filesystem {
				continue
			}
			for _, p := range fs.Peers {
				if p.UUID == peer {
					id := strconv.FormatUint(status.DaemonID, 10)
					if registered[id] {
						return nil, fmt.Errorf("duplicate registration for service %s", id)
					}
					registered[id] = true
				}
			}
		}
	}
	return registered, nil
}

// redistributionCandidate finds the single new identity in one namespace
// alongside the survivor. The case starts only one new daemon.
func redistributionCandidate(prior, current map[string]bool, survivor string) string {
	if len(current) != 2 || !current[survivor] {
		return ""
	}
	for id := range current {
		if id != "0" && id != "" && !prior[id] && id != survivor {
			return id
		}
	}
	return ""
}

var errRedistributionInFlight = errors.New("directory reassignment in progress")

// redistributionSample is one read of the directory distribution after the
// replacement joined.
type redistributionSample struct {
	Distribution []byte
	// Admitted is the membership with which the window began, Before and After
	// the one on either side of the read.
	Admitted, Before, After redistributionMembership
	// Survivor and Replacement are the watchers of the two daemons.
	Survivor, Replacement string
	// Directories is the number of mirrored directories.
	Directories int
}

// judgeRedistribution requires matching peer membership on both sides of
// the distribution read. A complete 4/0 map differs from unreadable or stale
// evidence. Only keeping all directories on the survivor is the target
// symptom; moving all directories to the replacement is a different result.
func judgeRedistribution(got redistributionSample) ([]string, error) {
	expected, before, after := got.Admitted, got.Before, got.After
	if got.Survivor == got.Replacement || len(expected.watchers) != 2 || len(expected.services) != 2 ||
		!expected.watchers[got.Survivor] || !expected.watchers[got.Replacement] ||
		!maps.Equal(expected.watchers, before.watchers) || !maps.Equal(expected.watchers, after.watchers) ||
		!maps.Equal(expected.services, before.services) || !maps.Equal(expected.services, after.services) {
		return nil, fmt.Errorf("observed membership before %+v and after %+v must match admitted services and watchers %+v", before, after, expected)
	}
	var distribution struct {
		Mapping map[string]string `json:"mapping"`
	}
	if err := decode(got.Distribution, &distribution); err != nil {
		return nil, err
	}
	if len(distribution.Mapping) != 2 {
		return nil, fmt.Errorf("expected two distribution entries, got %d", len(distribution.Mapping))
	}
	count := func(id string) (int, error) {
		value, ok := strings.CutSuffix(distribution.Mapping[id], " directories")
		n, err := strconv.Atoi(value)
		if !ok || err != nil || n < 0 || n > got.Directories || strconv.Itoa(n) != value {
			return 0, fmt.Errorf("invalid directory count %q for instance %s", distribution.Mapping[id], id)
		}
		return n, nil
	}
	kept, err := count(got.Survivor)
	if err != nil {
		return nil, err
	}
	moved, err := count(got.Replacement)
	if err != nil {
		return nil, err
	}
	if kept+moved < got.Directories {
		return nil, errRedistributionInFlight
	}
	if kept+moved != got.Directories {
		return nil, fmt.Errorf("distribution accounts for %d directories, want %d", kept+moved, got.Directories)
	}
	if kept == 0 {
		return nil, fmt.Errorf("all directories moved to the replacement without redistribution")
	}
	if moved == 0 {
		return []string{fmt.Sprintf("the MGR kept all directories on the survivor after the replacement joined: %s", got.Distribution)}, nil
	}
	return nil, nil
}

// CephFSPeerStatusDirectories reads one reply of `fs mirror peer status
// <fs>@<id> <peer>` as the per-directory entries {directory: entry}, for test
// oracles that read the daemon independently of the fixture. Squid and
// Tentacle print that flat object. Umbrella 21.2.0 nests each entry as
// {"metrics": {directory: {"peer": {peer: entry}}}}; the nested shape must
// name only the queried peer. Duplicate keys are refused at any depth before
// map decoding, which keeps only the last one, could hide a directory.
func CephFSPeerStatusDirectories(data []byte, peerID string) (map[string]json.RawMessage, error) {
	if err := uniqueKeys(data); err != nil {
		return nil, errors.Join(fmt.Errorf("peer status is not strict JSON: %s", data), err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil || top == nil {
		return nil, fmt.Errorf("peer status is not an object: %s", data)
	}
	metrics, nested := top["metrics"]
	if !nested {
		return top, nil
	}
	var directories map[string]struct {
		Peer map[string]json.RawMessage `json:"peer"`
	}
	if len(top) != 1 || json.Unmarshal(metrics, &directories) != nil || directories == nil {
		return nil, fmt.Errorf("nested peer status is malformed: %s", data)
	}
	entries := make(map[string]json.RawMessage, len(directories))
	for directory, value := range directories {
		entry, ok := value.Peer[peerID]
		if !ok || len(value.Peer) != 1 {
			return nil, fmt.Errorf("nested peer status of %s names other peers than %s: %s", directory, peerID, data)
		}
		entries[directory] = entry
	}
	return entries, nil
}

// Reject duplicate and case-aliased names before Unmarshal can silently replace an observation.
func uniqueKeys(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var walk func() error
	walk = func() error {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		switch tok {
		case json.Delim('{'):
			keys := map[string]bool{}
			for dec.More() {
				key, err := dec.Token()
				if err != nil {
					return err
				}
				name, ok := key.(string)
				if !ok || keys[strings.ToLower(name)] {
					return errors.New("invalid or duplicate object key")
				}
				keys[strings.ToLower(name)] = true
				if err := walk(); err != nil {
					return err
				}
			}
		case json.Delim('['):
			for dec.More() {
				if err := walk(); err != nil {
					return err
				}
			}
		default:
			return nil
		}
		_, err = dec.Token()
		return err
	}
	return walk()
}

func decode(data []byte, dst any) error {
	if err := uniqueKeys(data); err != nil {
		return err
	}
	return json.Unmarshal(data, dst)
}
