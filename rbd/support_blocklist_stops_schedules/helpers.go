package support_blocklist_stops_schedules

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const image = "mirrored/image"

// manager is the active manager in "ceph mgr dump".
type manager struct {
	ID      int      `json:"active_gid"`
	Clients []client `json:"active_clients"`
}

type client struct {
	Addresses []struct {
		Address string `json:"addr"`
		Nonce   uint64 `json:"nonce"`
	} `json:"addrvec"`
}

// addresses returns the addresses of the clients as the blocklist takes them.
func (m manager) addresses() []string {
	var all []string
	for _, client := range m.Clients {
		for _, a := range client.Addresses {
			all = append(all, fmt.Sprintf("%s/%d", a.Address, a.Nonce))
		}
	}
	return all
}

func activeManager(lab *harness.Lab) manager {
	lab.T.Helper()
	m := harness.Decode[manager](lab.T, lab.Exec("ceph", "mgr", "dump", "--format", "json"))
	lab.T.Logf("manager %d with the clients %v", m.ID, m.addresses())
	return m
}

func requireClients(t *testing.T, m manager) {
	t.Helper()
	if len(m.addresses()) == 0 {
		t.Fatalf("condition not established: the manager has no clients: %+v", m)
	}
}

// restartManager restarts the container of the only manager. After "ceph mgr fail"
// the same process could become active again.
func restartManager(lab *harness.Lab) {
	lab.T.Helper()
	managers, err := lab.Cluster.Managers(lab.Ctx)
	if err != nil || len(managers) != 1 {
		lab.T.Fatalf("got %d managers, want 1: %v", len(managers), err)
	}
	timeout := 30 * time.Second
	if err := managers[0].Stop(lab.Ctx, &timeout); err != nil {
		lab.T.Fatal(err)
	}
	if err := managers[0].Start(lab.Ctx); err != nil {
		lab.T.Fatal(err)
	}
}

// snapshot is an entry of "rbd snap ls --all".
type snapshot struct {
	ID        int `json:"id"`
	Namespace struct {
		Type string `json:"type"`
	} `json:"namespace"`
}

// lastMirror returns the highest ID of a mirror snapshot. The IDs only grow, also
// when old snapshots are removed.
func lastMirror(snapshots []snapshot) int {
	last := 0
	for _, s := range snapshots {
		if strings.HasPrefix(s.Namespace.Type, "mirror") {
			last = max(last, s.ID)
		}
	}
	return last
}

func readLastMirrorSnapshot(ctx context.Context, lab *harness.Lab) (int, error) {
	code, out, err := harness.ExecCombined(ctx, lab.Client, "rbd", "snap", "ls", "--all", image, "--format", "json")
	if err != nil {
		return 0, err
	}
	var snapshots []snapshot
	if err := json.Unmarshal(out, &snapshots); code != 0 || err != nil {
		return 0, fmt.Errorf("the snapshots of %s: exit code %d, %v: %s", image, code, err, out)
	}
	return lastMirror(snapshots), nil
}

// lastMirrorSnapshot returns the highest ID of a mirror snapshot of the image.
func lastMirrorSnapshot(lab *harness.Lab) int {
	lab.T.Helper()
	last, err := readLastMirrorSnapshot(lab.Ctx, lab)
	if err != nil {
		lab.T.Fatal(err)
	}
	return last
}

// requireTwoSnapshots waits at most five minutes until the schedule has made two more
// snapshots.
func requireTwoSnapshots(lab *harness.Lab) {
	lab.T.Helper()
	last, seen := lastMirrorSnapshot(lab), 0
	polled, err := harness.Poll(lab.Ctx, 5*time.Minute, 30*time.Second, 5*time.Second, func(ctx context.Context) (int, bool, error) {
		now, err := readLastMirrorSnapshot(ctx, lab)
		if err != nil {
			return seen, false, err
		}
		if now > last {
			last = now
			seen++
		}
		return seen, seen >= 2, nil
	})
	if err != nil {
		lab.T.Fatalf("control not established: the schedule made %d snapshots: %v", seen, err)
	}
	lab.T.Logf("two more snapshots after %s", polled.Elapsed.Round(time.Second))
}
