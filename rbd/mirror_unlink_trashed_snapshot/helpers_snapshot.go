package mirror_unlink_trashed_snapshot

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/testcontainers/testcontainers-go"
)

// snapshot is an entry of "rbd snap ls --all". A mirror snapshot has the peers that are still
// linked to it, and a snapshot in the trash has its former type and name.
type snapshot struct {
	ID        uint64 `json:"id"`
	Name      string `json:"name"`
	Namespace struct {
		Type                  string   `json:"type"`
		State                 string   `json:"state"`
		MirrorPeerUUIDs       []string `json:"mirror_peer_uuids"`
		Complete              *bool    `json:"complete"`
		PrimarySnapID         uint64   `json:"primary_snap_id"`
		OriginalNamespaceType string   `json:"original_namespace_type"`
		OriginalName          string   `json:"original_name"`
	} `json:"namespace"`
}

func readSnapshots(ctx context.Context, client testcontainers.Container) ([]snapshot, string, error) {
	code, out, err := harness.ExecCombined(ctx, client, "rbd", "snap", "ls", "--all", "--format", "json", image)
	if err != nil || code != 0 {
		return nil, string(out), fmt.Errorf("list the snapshots: exit code %d, %v: %s", code, err, out)
	}
	var snapshots []snapshot
	if err := json.Unmarshal(out, &snapshots); err != nil {
		return nil, string(out), fmt.Errorf("list the snapshots: %w: %s", err, out)
	}
	return snapshots, string(out), nil
}

// listSnapshots returns the snapshots of the image on the source.
func listSnapshots(lab *harness.Lab) []snapshot {
	lab.T.Helper()
	snapshots, _, err := readSnapshots(lab.Ctx, lab.RBDMirror.Source.Client)
	if err != nil {
		lab.T.Fatal(err)
	}
	return snapshots
}

func findSnapshot(snapshots []snapshot, id uint64) (snapshot, bool) {
	i := slices.IndexFunc(snapshots, func(s snapshot) bool { return s.ID == id })
	if i < 0 {
		return snapshot{}, false
	}
	return snapshots[i], true
}

// newMirrorSnapshot returns the one complete mirror snapshot of the source that was not there
// before.
func newMirrorSnapshot(lab *harness.Lab, before []snapshot) snapshot {
	lab.T.Helper()
	created := slices.DeleteFunc(listSnapshots(lab), func(s snapshot) bool {
		_, old := findSnapshot(before, s.ID)
		return old
	})
	if len(created) != 1 || created[0].Namespace.Type != "mirror" || created[0].Namespace.State != "primary" || created[0].Namespace.Complete == nil || !*created[0].Namespace.Complete {
		lab.T.Fatalf("condition not established: there is not one new complete mirror snapshot: %+v", created)
	}
	lab.T.Logf("mirror snapshot %d %s", created[0].ID, created[0].Name)
	return created[0]
}

// waitForCompleteCopy waits until the newest snapshot of the destination is a complete copy
// of the snapshot.
func waitForCompleteCopy(lab *harness.Lab, primary snapshot) {
	lab.T.Helper()
	last, err := harness.Poll(lab.Ctx, 2*time.Minute, 20*time.Second, 2*time.Second, func(ctx context.Context) (string, bool, error) {
		snapshots, raw, err := readSnapshots(ctx, lab.RBDMirror.Destination.Client)
		if err != nil || len(snapshots) == 0 {
			return raw, false, nil
		}
		n := snapshots[len(snapshots)-1].Namespace
		return raw, n.Type == "mirror" && n.State == "non-primary" && n.PrimarySnapID == primary.ID && n.Complete != nil && *n.Complete, nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the destination has no complete copy of the snapshot %d: %v; last %s", primary.ID, err, last.Value)
	}
	lab.T.Logf("the snapshots of the destination: %s", last.Value)
}

// requireReceiverLinked requires that the receiver is still linked to the snapshot.
func requireReceiverLinked(lab *harness.Lab, primary snapshot) {
	lab.T.Helper()
	peer := receiverPeer(lab)
	s, found := findSnapshot(listSnapshots(lab), primary.ID)
	if !found || s.Namespace.Type != "mirror" || !slices.Contains(s.Namespace.MirrorPeerUUIDs, peer) {
		lab.T.Fatalf("condition not established: the peer %s is not linked to the snapshot %d: %+v", peer, primary.ID, s)
	}
}

// receiverPeer returns the UUID that the source has for the destination.
func receiverPeer(lab *harness.Lab) string {
	lab.T.Helper()
	peers := harness.Decode[struct {
		Peers []struct {
			UUID     string `json:"uuid"`
			SiteName string `json:"site_name"`
		} `json:"peers"`
	}](lab.T, onSource(lab, "mirror", "pool", "info", pool, "--format", "json")).Peers
	for _, peer := range peers {
		if peer.SiteName == "destination" && peer.UUID != "" {
			return peer.UUID
		}
	}
	lab.T.Fatalf("the source has no peer for the destination: %+v", peers)
	return ""
}

func requireTrashed(lab *harness.Lab, primary snapshot) {
	lab.T.Helper()
	s, _ := findSnapshot(listSnapshots(lab), primary.ID)
	if n := s.Namespace; n.Type != "trash" || n.OriginalNamespaceType != "mirror" || n.OriginalName != primary.Name {
		lab.T.Fatalf("condition not established: the snapshot %d %s is not in the trash: %+v", primary.ID, primary.Name, s)
	}
}
