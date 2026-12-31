package sync_user_mode_ignores_read_permission

import (
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw/multisite"
)

// syncPipe is a pipe of a sync group.
type syncPipe struct {
	group *multisite.SyncGroup
	id    string
}

// createPipeActingAs lets the realm replicate from the source to the destination, creates a
// pipe from the input bucket to the output bucket that acts as the user, and waits until the
// destination has this policy.
func createPipeActingAs(lab *harness.Lab, u user) syncPipe {
	lab.T.Helper()
	allowSync(lab)
	group, err := lab.Realm.CreateSyncGroup(lab.Ctx, multisite.SyncPolicyScope{Bucket: input}, multisite.SyncGroupConfig{ID: "user-mode", Status: multisite.SyncEnabled})
	if err != nil {
		lab.T.Fatal(err)
	}
	pipe := multisite.SyncPipeConfig{
		ID: "as-user", SourceZones: []string{"source"}, DestinationZones: []string{"destination"},
		SourceBucket: &multisite.SyncBucketSelector{Name: input}, DestinationBucket: &multisite.SyncBucketSelector{Name: output},
		User: u.User, DestinationOwner: u.User,
	}
	if err := group.CreatePipe(lab.Ctx, pipe); err != nil {
		lab.T.Fatal(err)
	}
	status, err := group.WaitBucketPolicyReady(lab.Ctx, "destination")
	if err != nil || !status.Imported {
		lab.T.Fatalf("condition not established: the destination does not have the policy: %+v, %v", status, err)
	}
	return syncPipe{group, pipe.ID}
}

// allowSync permits the replication from the source to the destination for the whole realm.
// Only a pipe of a bucket enables it.
func allowSync(lab *harness.Lab) {
	lab.T.Helper()
	// The gateways have created pools of their own.
	lab.WaitClean(lab.On("source"))
	lab.WaitClean(lab.On("destination"))
	group, err := lab.Realm.CreateSyncGroup(lab.Ctx, multisite.SyncPolicyScope{}, multisite.SyncGroupConfig{ID: "permission", Status: multisite.SyncAllowed})
	if err != nil {
		lab.T.Fatal(err)
	}
	if err := group.CreateFlow(lab.Ctx, multisite.SyncFlowConfig{SourceZone: "source", DestinationZone: "destination"}); err != nil {
		lab.T.Fatal(err)
	}
	if err := group.CreatePipe(lab.Ctx, multisite.SyncPipeConfig{ID: "permit", SourceZones: []string{"source"}, DestinationZones: []string{"destination"}}); err != nil {
		lab.T.Fatal(err)
	}
	if err := group.Apply(lab.Ctx); err != nil {
		lab.T.Fatal(err)
	}
	if _, err := lab.Realm.WaitSyncReady(lab.Ctx, "destination", "source"); err != nil {
		lab.T.Fatal(err)
	}
}

// waitCaughtUp waits until the destination has processed every write to the input bucket.
func (p syncPipe) waitCaughtUp(lab *harness.Lab) {
	lab.T.Helper()
	status, err := p.group.WaitBucketSyncReady(lab.Ctx, p.id, "source", "destination")
	if err != nil || !status.CaughtUp || status.Shards <= 0 || status.BehindShards != 0 {
		lab.T.Fatalf("condition not established: the destination has not caught up: %+v, %v", status, err)
	}
}

// waitForReplica waits up to four minutes until the destination has the object.
func waitForReplica(lab *harness.Lab, u user, object string) {
	lab.T.Helper()
	if err := pollReplica(lab.Ctx, 4*time.Minute, time.Second, u.atDestination, "/"+output+"/"+object, content(object)); err != nil {
		lab.T.Fatalf("condition not established: no replica of %s: %v", object, err)
	}
}

// replicaAppears looks for a replica for the given time, and once more after the
// destination has processed every write.
func replicaAppears(lab *harness.Lab, u user, object string, pipe syncPipe, during time.Duration) bool {
	lab.T.Helper()
	look := func() bool {
		_, found, err := getObject(lab.Ctx, u.atDestination, "/"+output+"/"+object)
		if err != nil {
			lab.T.Fatal(err)
		}
		return found
	}
	appeared := false
	for end := time.Now().Add(during); time.Now().Before(end) && !appeared; time.Sleep(time.Second) {
		appeared = look()
	}
	pipe.waitCaughtUp(lab)
	return look() || appeared
}
