package sync_policy_translation_test

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw/multisite"
)

const (
	userModeInput, userModeOutput = "/tc-sync-mode-input", "/tc-sync-mode-output"

	deniedObject   = "/auth/denied"
	readableObject = "/auth/readable"
)

func userModePayload(path string) []byte {
	return bytes.Repeat([]byte("user mode "+path+"\n"), 2048)
}

// userModeCase is the sync group with the one pipe that acts as user B.
type userModeCase struct {
	t     *testing.T
	ctx   context.Context
	f     *syncFixture
	group *multisite.SyncGroup
	pipe  string
	// The grants use object ACLs, because Squid does not evaluate the source
	// bucket policy for a user-mode pipe. With both ACLs B may read the ACL,
	// which Tentacle and later require before the data. They differ only in
	// B's permission to read the data.
	aclOnly, aclAndData http.Header
}

// newUserModeCase creates the buckets and the pipe and waits until the
// destination has the policy.
func newUserModeCase(lab *harness.Lab, f *syncFixture) *userModeCase {
	t, ctx := lab.T, lab.Ctx
	t.Helper()
	s3Request(t, ctx, f.a, http.MethodPut, userModeInput, f.bucketBody, nil, http.StatusOK)
	s3Request(t, ctx, f.b, http.MethodPut, userModeOutput, f.bucketBody, nil, http.StatusOK)
	group, err := f.link.CreateSyncGroup(ctx, multisite.SyncPolicyScope{Bucket: strings.TrimPrefix(userModeInput, "/")}, multisite.SyncGroupConfig{ID: "user-mode", Status: multisite.SyncEnabled})
	if err != nil {
		t.Fatal(err)
	}
	CleanupRGWTranslationSyncGroup(t, group)
	pipe := multisite.SyncPipeConfig{ID: "as-owner-b", SourceZones: []string{"source"}, DestinationZones: []string{"destination"}, SourceBucket: &multisite.SyncBucketSelector{Name: strings.TrimPrefix(userModeInput, "/")}, DestinationBucket: &multisite.SyncBucketSelector{Name: strings.TrimPrefix(userModeOutput, "/")}, Prefix: "auth/", User: f.ownerB, DestinationOwner: f.ownerB}
	if err := group.CreatePipe(ctx, pipe); err != nil {
		t.Fatal(err)
	}
	WaitRGWTranslationPolicyReady(t, ctx, group)
	idA, idB := "id="+f.ownerA.ID(), "id="+f.ownerB.ID()
	return &userModeCase{t: t, ctx: ctx, f: f, group: group, pipe: pipe.ID,
		aclOnly:    http.Header{"X-Amz-Grant-Full-Control": {idA}, "X-Amz-Grant-Read-Acp": {idB}},
		aclAndData: http.Header{"X-Amz-Grant-Full-Control": {idA}, "X-Amz-Grant-Read-Acp": {idB}, "X-Amz-Grant-Read": {idB}},
	}
}

func (c *userModeCase) write(path string, acl http.Header) {
	c.t.Helper()
	s3Request(c.t, c.ctx, c.f.a, http.MethodPut, userModeInput+path, userModePayload(path), acl, http.StatusOK)
}

// readAsUser requires that B itself reads both ACLs and the readable object at
// the source and returns the status of its read of the denied object.
func (c *userModeCase) readAsUser() int {
	c.t.Helper()
	for _, path := range []string{deniedObject, readableObject} {
		s3Request(c.t, c.ctx, c.f.b, http.MethodGet, userModeInput+path+"?acl", nil, nil, http.StatusOK)
	}
	c.requireDirectRead(readableObject)
	refusal := harness.S3Do(c.t, c.ctx, c.f.b, "s3", http.MethodGet, userModeInput+deniedObject, nil, nil)
	if code := harness.S3ErrorCode(refusal.Body); refusal.Code == http.StatusForbidden && code != "AccessDenied" {
		c.t.Fatalf("the source refused the pipe's user with %s, want AccessDenied", code)
	}
	return refusal.Code
}

func (c *userModeCase) requireDirectRead(path string) {
	c.t.Helper()
	if got := s3Request(c.t, c.ctx, c.f.b, http.MethodGet, userModeInput+path, nil, nil, http.StatusOK); !bytes.Equal(got, userModePayload(path)) {
		c.t.Fatalf("the pipe's user read wrong bytes from %s at the source", path)
	}
}

// observeBeforeGrant waits for the readable object, which shows that the pipe
// works as B, and looks for the denied one for 35 seconds and after a
// checkpoint, which shows that the destination has also processed it.
func (c *userModeCase) observeBeforeGrant(o *userModeObservation) {
	c.t.Helper()
	waitReplica(c.t, c.ctx, c.f.destB, userModeOutput+readableObject, userModePayload(readableObject))
	_, o.readable = c.replica(readableObject)
	look := func() {
		if _, found := c.replica(deniedObject); found {
			o.beforeGrant = true
		}
	}
	for end := time.Now().Add(35 * time.Second); time.Now().Before(end); time.Sleep(time.Second) {
		look()
	}
	WaitOwnedBucketCheckpoint(c.t, c.ctx, c.group, c.pipe)
	look()
}

// grantRead lets B read the data of the object. Nothing else about the object
// changes, so its arrival attributes the earlier absence to the permission.
func (c *userModeCase) grantRead(path string) {
	c.t.Helper()
	s3Request(c.t, c.ctx, c.f.a, http.MethodPut, userModeInput+path+"?acl", nil, c.aclAndData, http.StatusOK)
	c.requireDirectRead(path)
}

func (c *userModeCase) observeAfterGrant(o *userModeObservation) {
	c.t.Helper()
	waitReplica(c.t, c.ctx, c.f.destB, userModeOutput+deniedObject, userModePayload(deniedObject))
	_, o.afterGrant = c.replica(deniedObject)
	WaitOwnedBucketCheckpoint(c.t, c.ctx, c.group, c.pipe)
}

// removePolicy removes the sync group. That stops later replication only, so
// both replicas must stay.
func (c *userModeCase) removePolicy() {
	c.t.Helper()
	if err := c.group.Remove(c.ctx); err != nil {
		c.t.Fatal(err)
	}
	for _, path := range []string{deniedObject, readableObject} {
		if got, found := c.replica(path); !found || !bytes.Equal(got, userModePayload(path)) {
			c.t.Fatalf("removing the sync group changed the replica of %s: found=%t, %d bytes", path, found, len(got))
		}
	}
}

// replica returns the object at the destination, or false if it is absent.
func (c *userModeCase) replica(path string) ([]byte, bool) {
	c.t.Helper()
	return readObject(c.t, c.ctx, c.f.destB, userModeOutput+path)
}
