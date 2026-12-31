package failback_aborts_secondary_gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// admin runs radosgw-admin in a zone, whose gateway does not have to run.
func admin(lab *harness.Lab, zone string, args ...string) []byte {
	lab.T.Helper()
	out, err := lab.Realm.ZoneAdmin(lab.Ctx, zone, args...)
	if err != nil {
		lab.T.Fatalf("%s: radosgw-admin %s %s: %v", zone, args[0], args[1], err)
	}
	return out
}

func stopGateway(lab *harness.Lab, zone string) {
	lab.T.Helper()
	timeout := 10 * time.Second
	if err := lab.Zone(zone).Gateway.Stop(lab.Ctx, &timeout); err != nil {
		lab.T.Fatal(err)
	}
}

func startGateway(lab *harness.Lab, zone string) {
	lab.T.Helper()
	if err := lab.Zone(zone).Gateway.Start(lab.Ctx); err != nil {
		lab.T.Fatal(err)
	}
}

// period is the part of radosgw-admin period get that the test reads. SyncStatus is the list
// of how far the master had synced each shard of the log before the period.
type period struct {
	RealmEpoch int      `json:"realm_epoch"`
	SyncStatus []string `json:"sync_status"`
}

func readPeriod(lab *harness.Lab, zone string) period {
	lab.T.Helper()
	p := harness.Decode[period](lab.T, string(admin(lab, zone, "period", "get")))
	lab.T.Logf("the period of the zone %s: %+v", zone, p)
	return p
}

func pullPeriod(lab *harness.Lab, to, from string) {
	lab.T.Helper()
	if err := lab.Realm.PullPeriod(lab.Ctx, to, from); err != nil {
		lab.T.Fatal(err)
	}
}

func requireEpoch(t *testing.T, p period, epoch int) {
	t.Helper()
	if p.RealmEpoch != epoch {
		t.Fatalf("condition not established: the period has the realm epoch %d, want %d", p.RealmEpoch, epoch)
	}
}

func requireNoSyncStatus(t *testing.T, p period) {
	t.Helper()
	if len(p.SyncStatus) != 0 {
		t.Fatalf("condition not established: the period has a sync status: %+v", p)
	}
}

// waitForPeriod waits until the metadata sync of the second zone has reached the period.
func waitForPeriod(lab *harness.Lab, p period) {
	lab.T.Helper()
	last, err := harness.Poll(lab.Ctx, 4*time.Minute, time.Minute, 2*time.Second, func(ctx context.Context) (int, bool, error) {
		out, err := lab.Realm.ZoneAdmin(ctx, "second", "metadata", "sync", "status")
		if err != nil {
			return 0, false, err
		}
		var status struct {
			Sync struct {
				Info struct {
					RealmEpoch int `json:"realm_epoch"`
				} `json:"info"`
			} `json:"sync_status"`
		}
		if err := json.Unmarshal(out, &status); err != nil {
			return 0, false, err
		}
		epoch := status.Sync.Info.RealmEpoch
		return epoch, epoch == p.RealmEpoch, nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the metadata sync at the realm epoch %d: it is at %d: %v", p.RealmEpoch, last.Value, err)
	}
}

func createUser(lab *harness.Lab, zone, user string) {
	lab.T.Helper()
	admin(lab, zone, "user", "create", "--uid", user, "--display-name", user)
}

// second is the state of the second zone: whether its gateway runs, and whether it has the
// user. Crash is about a gateway that has stopped.
type second struct {
	Running, Synced bool
	Crash           crash
}

func requireSynced(lab *harness.Lab, user string) {
	lab.T.Helper()
	if got := waitForUser(lab, user); got != (second{Running: true, Synced: true}) {
		lab.T.Fatalf("control not established: the user %s: %+v", user, got)
	}
}

// waitForUser waits until the second zone has the user, or until its gateway has stopped.
func waitForUser(lab *harness.Lab, user string) second {
	lab.T.Helper()
	gateway := lab.Zone("second").Gateway
	last, err := harness.Poll(lab.Ctx, 4*time.Minute, time.Minute, 2*time.Second, func(ctx context.Context) (second, bool, error) {
		state, err := gateway.State(ctx)
		if err != nil || !state.Running {
			return second{}, true, err
		}
		out, err := lab.Realm.ZoneAdmin(ctx, "second", "user", "list")
		if err != nil {
			return second{Running: true}, false, err
		}
		var users []string
		if err := json.Unmarshal(out, &users); err != nil {
			return second{Running: true}, false, err
		}
		got := second{Running: true, Synced: slices.Contains(users, user)}
		return got, got.Synced, nil
	})
	got := last.Value
	if !got.Running {
		logs, err := gateway.Logs(lab.Ctx)
		if err != nil {
			lab.T.Fatal(err)
		}
		log, err := io.ReadAll(logs)
		if err := errors.Join(err, logs.Close()); err != nil {
			lab.T.Fatal(err)
		}
		got.Crash = crashReport(string(log))
		if _, backtrace, found := strings.Cut(string(log), "*** Caught signal"); found {
			lab.T.Logf("the abort of the gateway:%.6000s", backtrace)
		}
	}
	lab.T.Logf("the user %s in the second zone: %+v, %v", user, got, err)
	return got
}
