package dashboard_evict_one_client_evicts_all

import (
	"context"
	_ "embed"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// statesFile has the states of the clients in the client container.
const statesFile = "/tmp/states.json"

// clientsProgram has two libcephfs clients that write until it is killed.
//
//go:embed write_with_two_clients.py
var clientsProgram string

// state is what a client reports about itself.
type state struct {
	ID     int  `json:"id"`
	Writes bool `json:"writes"`
}

// startTwoClients ends the clients of an earlier case, starts two new ones, waits until
// both write and returns their IDs.
func startTwoClients(lab *harness.Lab) (first, second int) {
	lab.T.Helper()
	lab.Exec("sh", "-c", "[ ! -e /tmp/clients.pid ] || kill -9 $(cat /tmp/clients.pid); rm -f "+statesFile)
	lab.Exec("sh", "-c", `nohup python3 -c "$0" "$1" "$2" >/tmp/clients.out 2>&1 & echo $! > /tmp/clients.pid`, clientsProgram, lab.FS.FilesystemName, statesFile)
	polled, err := harness.Poll(lab.Ctx, time.Minute, 15*time.Second, time.Second, func(ctx context.Context) ([]state, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.Client, "cat", statesFile)
		if err != nil || code != 0 {
			return nil, false, err
		}
		states := harness.Decode[[]state](lab.T, string(out))
		return states, len(states) == 2 && states[0].Writes && states[1].Writes, nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: two clients that write: %v", err)
	}
	lab.T.Logf("clients: %+v", polled.Value)
	return polled.Value[0].ID, polled.Value[1].ID
}

// fate reports whether a client still has its session and can write.
type fate struct{ Session, Writes bool }

// fates is what became of the client that was evicted and of the other one.
type fates struct{ Chosen, Other fate }

var (
	bothEvicted       = fates{}
	onlyChosenEvicted = fates{Other: fate{Session: true, Writes: true}}
)

// observeFates gives the clients 20 seconds to notice an eviction and reads what became of
// them.
func observeFates(lab *harness.Lab, chosen, other int) fates {
	lab.T.Helper()
	time.Sleep(20 * time.Second)
	sessions := harness.Decode[[]struct {
		ID int `json:"id"`
	}](lab.T, lab.Exec("sh", "-c", "ceph tell mds."+lab.FS.FilesystemName+":0 session ls --format json 2>/dev/null"))
	states := harness.Decode[[]state](lab.T, lab.Exec("cat", statesFile))
	fateOf := func(id int) (f fate) {
		for _, s := range sessions {
			f.Session = f.Session || s.ID == id
		}
		for _, s := range states {
			f.Writes = f.Writes || s.ID == id && s.Writes
		}
		return f
	}
	got := fates{Chosen: fateOf(chosen), Other: fateOf(other)}
	lab.T.Logf("after the eviction of client %d: %+v", chosen, got)
	return got
}

func requireOnlyChosenEvicted(t *testing.T, f fates) {
	t.Helper()
	if f != onlyChosenEvicted {
		t.Fatalf("control not established: the eviction with the CLI: %+v", f)
	}
}
