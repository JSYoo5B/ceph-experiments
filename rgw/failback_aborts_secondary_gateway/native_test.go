package failback_aborts_secondary_gateway_test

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

// TestFailback reports whether the gateway of the second zone aborts when the first zone
// becomes the master again.
func TestFailback(t *testing.T) {
	// Given two zones, of which the second syncs the users of the first. It goes on after a
	// new period with the same master.
	lab := harness.Start(t)
	createUser(t, lab, "first", "tc-start")
	requireSync(t, lab, "tc-start")
	admin(t, lab, "first", "period", "update", "--commit")
	createUser(t, lab, "first", "tc-period")
	requireSync(t, lab, "tc-period")
	start := currentPeriod(t, lab, "first").RealmEpoch
	waitEpoch(t, lab, start)

	// When the second zone becomes the master while the first is down, and the first then
	// takes over again.
	timeout := 10 * time.Second
	if err := lab.Zone("first").Gateway.Stop(lab.Ctx, &timeout); err != nil {
		t.Fatal(err)
	}
	admin(t, lab, "second", "zone", "modify", "--master", "--default")
	admin(t, lab, "second", "period", "update", "--commit", "--yes-i-really-mean-it")
	failover := currentPeriod(t, lab, "second")
	t.Logf("the period after the failover: %+v", failover)
	if failover.RealmEpoch != start+1 {
		t.Fatal("condition not established: the failover did not make the next period")
	}
	createUser(t, lab, "second", "tc-failover")
	if err := lab.Realm.PullPeriod(lab.Ctx, "first", "second"); err != nil {
		t.Fatal(err)
	}
	admin(t, lab, "first", "zone", "modify", "--master", "--default")
	admin(t, lab, "first", "period", "update", "--commit", "--yes-i-really-mean-it")
	current := currentPeriod(t, lab, "first")
	if current.RealmEpoch != start+2 || len(current.SyncStatus) != 0 {
		t.Fatalf("condition not established: the period after the failback: %+v", current)
	}
	if err := lab.Zone("first").Gateway.Start(lab.Ctx); err != nil {
		t.Fatal(err)
	}
	createUser(t, lab, "first", "tc-failback")

	// Then the gateway of an affected second zone aborts at the empty list of the failover, and a fixed one syncs the user.
	lab.Report(judge(waitUser(t, lab, "tc-failback"), start))
}

// admin runs radosgw-admin in a zone, whose gateway does not have to run.
func admin(t *testing.T, lab *harness.Lab, zone string, args ...string) []byte {
	t.Helper()
	out, err := lab.Realm.ZoneAdmin(lab.Ctx, zone, args...)
	if err != nil {
		t.Fatalf("%s: radosgw-admin %s %s: %v", zone, args[0], args[1], err)
	}
	return out
}

func currentPeriod(t *testing.T, lab *harness.Lab, zone string) period {
	t.Helper()
	return harness.Decode[period](t, string(admin(t, lab, zone, "period", "get")))
}

// waitEpoch waits until the metadata sync of the second zone has reached the period of the
// realm epoch.
func waitEpoch(t *testing.T, lab *harness.Lab, epoch int) {
	t.Helper()
	last, err := harness.Poll(lab.Ctx, 4*time.Minute, time.Minute, 2*time.Second, func(ctx context.Context) (syncStatus, bool, error) {
		out, err := lab.Realm.ZoneAdmin(ctx, "second", "metadata", "sync", "status")
		if err != nil {
			return syncStatus{}, false, err
		}
		var s syncStatus
		if err := json.Unmarshal(out, &s); err != nil {
			return s, false, err
		}
		return s, s.Status.Info.RealmEpoch == epoch, nil
	})
	t.Logf("the metadata sync of the second zone: %+v, realm epoch %d, second %+v", last.Value, epoch, currentPeriod(t, lab, "second"))
	if err != nil {
		t.Fatalf("condition not established: the metadata sync at the realm epoch %d: %+v: %v", epoch, last.Value, err)
	}
}

func createUser(t *testing.T, lab *harness.Lab, zone, user string) {
	t.Helper()
	admin(t, lab, zone, "user", "create", "--uid", user, "--display-name", user)
}

func requireSync(t *testing.T, lab *harness.Lab, user string) {
	t.Helper()
	if o := waitUser(t, lab, user); !o.Running || !o.Synced {
		t.Fatalf("control not established: the user %s: %+v", user, o)
	}
}

// waitUser waits until the second zone has the user, or until its gateway has stopped.
func waitUser(t *testing.T, lab *harness.Lab, user string) observation {
	t.Helper()
	gateway := lab.Zone("second").Gateway
	last, err := harness.Poll(lab.Ctx, 4*time.Minute, time.Minute, 2*time.Second, func(ctx context.Context) (observation, bool, error) {
		state, err := gateway.State(ctx)
		if err != nil || !state.Running {
			return observation{}, true, err
		}
		out, err := lab.Realm.ZoneAdmin(ctx, "second", "user", "list")
		if err != nil {
			return observation{Running: true}, false, err
		}
		var users []string
		if err := json.Unmarshal(out, &users); err != nil {
			return observation{Running: true}, false, err
		}
		o := observation{Running: true, Synced: slices.Contains(users, user)}
		return o, o.Synced, nil
	})
	o := last.Value
	if !o.Running {
		logs, err := gateway.Logs(lab.Ctx)
		if err != nil {
			t.Fatal(err)
		}
		log, err := io.ReadAll(logs)
		if err := errors.Join(err, logs.Close()); err != nil {
			t.Fatal(err)
		}
		o.Crash = crashReport(string(log))
		if _, backtrace, found := strings.Cut(string(log), "*** Caught signal"); found {
			t.Logf("the abort of the gateway:%.6000s", backtrace)
		}
	}
	t.Logf("the user %s in the second zone: %+v, %v", user, o, err)
	return o
}
