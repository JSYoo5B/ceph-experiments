package sync_pipe_priority_ignored

import (
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw/multisite"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw/placement"
)

const input, output = "tc-sync-input", "tc-sync-output"

// dataPools are the pools of the storage classes in both zones.
var dataPools = map[string]string{"STANDARD": "tc-sync-standard", "STANDARD_IA": "tc-sync-ia"}

// bucketSync replicates from the input bucket at the source to the output bucket at the
// destination, as far as its pipes select an object.
type bucketSync struct {
	owner                user
	destinationPlacement *placement.Placement
	group                *multisite.SyncGroup
	// pipes are the IDs of the pipes that exist.
	pipes []string
}

type pipe struct {
	id       string
	priority int32
	// class is the storage class of the replicas.
	class string
	// colors are the values of the tag "color" that the pipe selects.
	colors []string
}

// newBucketSync gives both zones a placement with the two storage classes and creates the
// buckets in it. The sync group has no pipe yet.
func newBucketSync(lab *harness.Lab) *bucketSync {
	lab.T.Helper()
	// The gateways have created pools of their own.
	lab.WaitClean(lab.On("source"))
	lab.WaitClean(lab.On("destination"))
	location, destinationPlacement := createPlacements(lab)
	allowSync(lab)
	owner := createUser(lab, "tc-sync-owner")
	createBucket(lab, owner, input, location)
	createBucket(lab, owner, output, location)
	group, err := lab.Realm.CreateSyncGroup(lab.Ctx, multisite.SyncPolicyScope{Bucket: input}, multisite.SyncGroupConfig{ID: "two-pipes", Status: multisite.SyncEnabled})
	if err != nil {
		lab.T.Fatal(err)
	}
	return &bucketSync{owner: owner, destinationPlacement: destinationPlacement, group: group}
}

// createPlacements returns the location constraint for buckets with the storage classes, and
// the placement of the destination.
func createPlacements(lab *harness.Lab) (string, *placement.Placement) {
	lab.T.Helper()
	// Data in the head object would not be in the pool of the storage class.
	inline := false
	config := placement.Config{Name: "tc-sync-tiered", IndexPool: "tc-sync-index", DataExtraPool: "tc-sync-extra", InlineData: &inline, StorageClasses: []placement.StorageClass{
		{Name: "STANDARD", DataPool: dataPools["STANDARD"]}, {Name: "STANDARD_IA", DataPool: dataPools["STANDARD_IA"]},
	}}
	source, err := placement.Create(lab.Ctx, lab.Realm.Source, config)
	if err != nil {
		lab.T.Fatal(err)
	}
	destination, err := placement.Create(lab.Ctx, lab.Realm.Destination, config)
	if err != nil {
		lab.T.Fatal(err)
	}
	if err := source.Apply(lab.Ctx, lab.Realm.Source); err != nil {
		lab.T.Fatal(err)
	}
	if err := lab.Realm.PullDestinationPeriod(lab.Ctx); err != nil {
		lab.T.Fatal(err)
	}
	if err := destination.Reload(lab.Ctx, lab.Realm.Destination); err != nil {
		lab.T.Fatal(err)
	}
	return source.LocationConstraint, destination
}

// allowSync permits the replication from the source to the destination for the whole realm.
// Only a pipe of a bucket enables it.
func allowSync(lab *harness.Lab) {
	lab.T.Helper()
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

// createPipe adds a pipe for the prefix published/.
func (s *bucketSync) createPipe(lab *harness.Lab, p pipe) {
	lab.T.Helper()
	config := multisite.SyncPipeConfig{
		ID: p.id, SourceZones: []string{"source"}, DestinationZones: []string{"destination"},
		SourceBucket: &multisite.SyncBucketSelector{Name: input}, DestinationBucket: &multisite.SyncBucketSelector{Name: output},
		Prefix: "published/", Priority: p.priority, DestinationStorageClass: p.class,
		DestinationPlacements: map[string]*placement.Placement{"destination": s.destinationPlacement},
	}
	for _, color := range p.colors {
		config.Tags = append(config.Tags, multisite.SyncObjectTag{Key: "color", Value: color})
	}
	if err := s.group.CreatePipe(lab.Ctx, config); err != nil {
		lab.T.Fatal(err)
	}
	s.pipes = append(s.pipes, p.id)
}

func (s *bucketSync) removePipe(lab *harness.Lab, id string) {
	lab.T.Helper()
	if err := s.group.RemovePipe(lab.Ctx, id); err != nil {
		lab.T.Fatal(err)
	}
	var left []string
	for _, p := range s.pipes {
		if p != id {
			left = append(left, p)
		}
	}
	s.pipes = left
}

// waitForPolicy waits until the destination has the current pipes.
func (s *bucketSync) waitForPolicy(lab *harness.Lab) {
	lab.T.Helper()
	status, err := s.group.WaitBucketPolicyReady(lab.Ctx, "destination")
	if err != nil || !status.Imported {
		lab.T.Fatalf("condition not established: the destination does not have the policy: %+v, %v", status, err)
	}
}

// waitCaughtUp waits until the destination has processed every write to the input bucket.
func (s *bucketSync) waitCaughtUp(lab *harness.Lab) {
	lab.T.Helper()
	status, err := s.group.WaitBucketSyncReady(lab.Ctx, s.pipes[len(s.pipes)-1], "source", "destination")
	if err != nil || !status.CaughtUp || status.Shards <= 0 || status.BehindShards != 0 {
		lab.T.Fatalf("condition not established: the destination has not caught up: %+v, %v", status, err)
	}
}

// noReplica is the storage class of an object that the destination does not have.
const noReplica = "no replica"

// waitForReplica waits up to four minutes until the destination has the object, and until it
// has processed every write. It returns the storage class of the replica.
func (s *bucketSync) waitForReplica(lab *harness.Lab, object string) string {
	lab.T.Helper()
	path := "/" + output + "/" + object
	if err := pollReplica(lab.Ctx, 4*time.Minute, time.Second, s.owner.atDestination, path, content(object)); err != nil && err != errNoReplica {
		lab.T.Fatal(err)
	}
	s.waitCaughtUp(lab)
	return s.replicaClass(lab, object)
}

// requireNoReplicas requires that none of the objects has a replica, neither during the given
// time nor after the destination has processed every write.
func (s *bucketSync) requireNoReplicas(lab *harness.Lab, during time.Duration, objects ...string) {
	lab.T.Helper()
	look := func() {
		for _, object := range objects {
			_, found, err := getObject(lab.Ctx, s.owner.atDestination, "/"+output+"/"+object)
			if err != nil {
				lab.T.Fatal(err)
			}
			if found {
				lab.T.Fatalf("control not established: no pipe selects %s, but it has a replica", object)
			}
		}
	}
	for end := time.Now().Add(during); time.Now().Before(end); time.Sleep(time.Second) {
		look()
	}
	s.waitCaughtUp(lab)
	look()
}

func requireClass(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("control not established: the replica has the storage class %q, want %q", got, want)
	}
}
