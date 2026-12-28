package sync_policy_translation_test

import (
	"bytes"
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw/multisite"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw/placement"
)

const (
	// The source bucket of the pipes, their destination bucket, and a source
	// bucket that no pipe names.
	priorityInput, priorityOutput, priorityOther = "/tc-sync-input", "/tc-sync-output", "/tc-sync-other"

	blueObject     = "/published/blue"
	redObject      = "/published/red"
	fallbackObject = "/published/fallback"
	reverseObject  = "/published/reverse"
)

// excludedObjects are the objects that must not replicate: a tag that no pipe
// has, no tag, another prefix, another source bucket and a write at the
// destination.
var excludedObjects = []string{"/published/green", "/published/untagged", "/private/blue", "/published/from-other-bucket", reverseObject}

var fallbackPayload = bytes.Repeat([]byte("new write after priority pipe removal\n"), 2048)

// translatedPayload is the content of the object at path, a bucket and a key.
func translatedPayload(path string) []byte {
	return bytes.Repeat([]byte("translated "+path+"\n"), 2048)
}

// priorityCase is the sync group with the two pipes.
type priorityCase struct {
	t     *testing.T
	ctx   context.Context
	f     *syncFixture
	group *multisite.SyncGroup
}

func newPriorityCase(lab *harness.Lab, f *syncFixture) *priorityCase {
	t, ctx := lab.T, lab.Ctx
	t.Helper()
	c := &priorityCase{t: t, ctx: ctx, f: f}
	for _, bucket := range []string{priorityInput, priorityOther} {
		c.request(f.a, http.MethodPut, bucket, f.bucketBody, nil, http.StatusOK)
	}
	c.request(f.b, http.MethodPut, priorityOutput, f.bucketBody, nil, http.StatusOK)
	group, err := f.link.CreateSyncGroup(ctx, multisite.SyncPolicyScope{Bucket: strings.TrimPrefix(priorityInput, "/")}, multisite.SyncGroupConfig{ID: "translation", Status: multisite.SyncEnabled})
	if err != nil {
		t.Fatal(err)
	}
	CleanupRGWTranslationSyncGroup(t, group)
	c.group = group
	return c
}

// createPipe adds a pipe for the objects under published/ that have one of the
// colors. It gives them to user B in the storage class and returns its ID.
func (c *priorityCase) createPipe(id string, priority int32, class string, colors ...string) string {
	c.t.Helper()
	pipe := multisite.SyncPipeConfig{ID: id, SourceZones: []string{"source"}, DestinationZones: []string{"destination"}, SourceBucket: &multisite.SyncBucketSelector{Name: strings.TrimPrefix(priorityInput, "/")}, DestinationBucket: &multisite.SyncBucketSelector{Name: strings.TrimPrefix(priorityOutput, "/")}, Prefix: "published/", DestinationOwner: c.f.ownerB, DestinationPlacements: map[string]*placement.Placement{"destination": c.f.destinationPlacement}, Priority: priority, DestinationStorageClass: class}
	for _, color := range colors {
		pipe.Tags = append(pipe.Tags, multisite.SyncObjectTag{Key: "color", Value: color})
	}
	if err := c.group.CreatePipe(c.ctx, pipe); err != nil {
		c.t.Fatal(err)
	}
	return id
}

func (c *priorityCase) waitPolicy() {
	c.t.Helper()
	WaitRGWTranslationPolicyReady(c.t, c.ctx, c.group)
}

// writeObjects writes the objects that the pipes select and those that they
// exclude, except the one at the destination.
func (c *priorityCase) writeObjects() {
	c.t.Helper()
	for _, object := range []struct{ path, color string }{{priorityInput + blueObject, "blue"}, {priorityInput + redObject, "red"}, {priorityInput + "/published/green", "green"}, {priorityInput + "/published/untagged", ""}, {priorityInput + "/private/blue", "blue"}, {priorityOther + "/published/from-other-bucket", "blue"}} {
		c.putTagged(c.f.a, object.path, object.color, translatedPayload(object.path))
	}
	if _, err := c.f.link.WaitSyncReady(c.ctx, "destination"); err != nil {
		c.t.Fatal(err)
	}
}

// observeBothPipes waits for the replicas of both pipes, reads them and then
// looks for excluded replicas for 35 seconds and after another checkpoint.
func (c *priorityCase) observeBothPipes(o *priorityObservation, high string) {
	c.t.Helper()
	f, blue, red := c.f, translatedPayload(priorityInput+blueObject), translatedPayload(priorityInput+redObject)
	waitReplica(c.t, c.ctx, f.destB, priorityOutput+blueObject, blue)
	waitReplica(c.t, c.ctx, f.destB, priorityOutput+redObject, red)
	WaitOwnedBucketCheckpoint(c.t, c.ctx, c.group, high)
	o.blue, o.red = c.inspect(blueObject, blue), c.inspect(redObject, red)
	// The replica belongs to B alone.
	c.request(f.destA, http.MethodGet, priorityOutput+blueObject, nil, nil, http.StatusForbidden)

	c.putTagged(f.destB, priorityOutput+reverseObject, "blue", translatedPayload(priorityOutput+reverseObject))
	for end := time.Now().Add(35 * time.Second); time.Now().Before(end); {
		c.lookForExcluded(o)
		time.Sleep(time.Second)
	}
	WaitOwnedBucketCheckpoint(c.t, c.ctx, c.group, high)
	c.lookForExcluded(o)
}

// lookForExcluded adds the excluded objects that have a replica now. The one
// written at the destination would have its replica at the source.
func (c *priorityCase) lookForExcluded(o *priorityObservation) {
	c.t.Helper()
	for _, path := range excludedObjects {
		client := c.f.destB
		if path == reverseObject {
			client = c.f.b
		}
		if _, found := readObject(c.t, c.ctx, client, priorityOutput+path); found && !slices.Contains(o.excluded, path) {
			o.excluded = append(o.excluded, path)
		}
	}
}

// removePipe removes a pipe and waits until the destination has the policy
// without it.
func (c *priorityCase) removePipe(id string) {
	c.t.Helper()
	if err := c.group.RemovePipe(c.ctx, id); err != nil {
		c.t.Fatal(err)
	}
	c.waitPolicy()
}

func (c *priorityCase) writeFallback() {
	c.t.Helper()
	c.putTagged(c.f.a, priorityInput+fallbackObject, "blue", fallbackPayload)
}

// observeLowPipe waits for the replica of the last write, reads it and reads
// the earlier replicas again.
func (c *priorityCase) observeLowPipe(o *priorityObservation, low string) {
	c.t.Helper()
	waitReplica(c.t, c.ctx, c.f.destB, priorityOutput+fallbackObject, fallbackPayload)
	WaitOwnedBucketCheckpoint(c.t, c.ctx, c.group, low)
	o.fallback = c.inspect(fallbackObject, fallbackPayload)
	o.afterBlue = c.inspect(blueObject, translatedPayload(priorityInput+blueObject))
	o.afterRed = c.inspect(redObject, translatedPayload(priorityInput+redObject))
}

func (c *priorityCase) removePolicy() {
	c.t.Helper()
	if err := c.group.Remove(c.ctx); err != nil {
		c.t.Fatal(err)
	}
}

// inspect reads the replica at path as B. The pool of its listed class must
// hold its bytes.
func (c *priorityCase) inspect(path string, want []byte) replica {
	c.t.Helper()
	got, found := readObject(c.t, c.ctx, c.f.destB, priorityOutput+path)
	if !found {
		return replica{missing: true}
	}
	class := replicaClass(c.t, c.ctx, c.f.destB, priorityOutput, strings.TrimPrefix(path, "/"))
	pool := map[string]string{"STANDARD": "tc-sync-standard", "STANDARD_IA": "tc-sync-ia"}[class]
	if pool == "" {
		c.t.Fatalf("missing or unknown class %q for %s", class, path)
	}
	RGWPlacementPoolPayload(c.t, c.ctx, c.f.destination, pool, class, got)
	return replica{class: class, changed: !bytes.Equal(got, want)}
}

func (c *priorityCase) request(client harness.S3Client, method, path string, data []byte, headers http.Header, want int) {
	c.t.Helper()
	s3Request(c.t, c.ctx, client, method, path, data, headers, want)
}

func (c *priorityCase) putTagged(client harness.S3Client, path, color string, payload []byte) {
	c.t.Helper()
	var headers http.Header
	if color != "" {
		headers = http.Header{"X-Amz-Tagging": []string{"color=" + color}}
	}
	c.request(client, http.MethodPut, path, payload, headers, http.StatusOK)
}
