package rgw_sync_policy_translation_test

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw/multisite"
)

// runUserMode reports whether a pipe that acts as ordinary user B replicates
// an object of user A that B may not read at the source.
func runUserMode(t *testing.T, ctx context.Context, f *syncFixture, image, network string) {
	const input, output = "/tc-sync-mode-input", "/tc-sync-mode-output"
	const denied, readable = "/auth/denied", "/auth/readable"
	s3Request(t, ctx, f.a, http.MethodPut, input, f.bucketBody, nil, http.StatusOK)
	s3Request(t, ctx, f.b, http.MethodPut, output, f.bucketBody, nil, http.StatusOK)
	group, err := f.link.CreateSyncGroup(ctx, multisite.SyncPolicyScope{Bucket: strings.TrimPrefix(input, "/")}, multisite.SyncGroupConfig{ID: "user-mode", Status: multisite.SyncEnabled})
	if err != nil {
		t.Fatal(err)
	}
	CleanupRGWTranslationSyncGroup(t, group)
	pipe := multisite.SyncPipeConfig{ID: "as-owner-b", SourceZones: []string{"source"}, DestinationZones: []string{"destination"}, SourceBucket: &multisite.SyncBucketSelector{Name: strings.TrimPrefix(input, "/")}, DestinationBucket: &multisite.SyncBucketSelector{Name: strings.TrimPrefix(output, "/")}, Prefix: "auth/", User: f.ownerB, DestinationOwner: f.ownerB}
	if err := group.CreatePipe(ctx, pipe); err != nil {
		t.Fatal(err)
	}
	WaitRGWTranslationPolicyReady(t, ctx, group)

	// The grants use object ACLs, because Squid does not evaluate the source
	// bucket policy for a user-mode pipe. B may read the ACL of both objects,
	// which Tentacle and later require before the data. The two objects differ
	// only in B's permission to read the data.
	idA, idB := "id="+f.ownerA.ID(), "id="+f.ownerB.ID()
	aclOnly := http.Header{"X-Amz-Grant-Full-Control": {idA}, "X-Amz-Grant-Read-Acp": {idB}}
	aclAndData := http.Header{"X-Amz-Grant-Full-Control": {idA}, "X-Amz-Grant-Read-Acp": {idB}, "X-Amz-Grant-Read": {idB}}
	payload := func(path string) []byte { return bytes.Repeat([]byte("user mode "+path+"\n"), 2048) }
	s3Request(t, ctx, f.a, http.MethodPut, input+denied, payload(denied), aclOnly, http.StatusOK)
	s3Request(t, ctx, f.a, http.MethodPut, input+readable, payload(readable), aclAndData, http.StatusOK)

	requireDirectRead := func(path string) {
		t.Helper()
		if got := s3Request(t, ctx, f.b, http.MethodGet, input+path, nil, nil, http.StatusOK); !bytes.Equal(got, payload(path)) {
			t.Fatalf("the pipe's user read wrong bytes from %s at the source", path)
		}
	}
	for _, path := range []string{denied, readable} {
		s3Request(t, ctx, f.b, http.MethodGet, input+path+"?acl", nil, nil, http.StatusOK)
	}
	requireDirectRead(readable)
	refusal := harness.RGWBackendSigned(t, ctx, f.b, "s3", http.MethodGet, input+denied, nil, nil)
	if code := harness.RGWBackendErrorCode(refusal.Body); refusal.Code == http.StatusForbidden && code != "AccessDenied" {
		t.Fatalf("the source refused the pipe's user with %s, want AccessDenied", code)
	}
	o := userModeObservation{directRead: refusal.Code}

	// The readable object shows that the pipe works as B. The checkpoint shows
	// that the destination has also processed the denied object.
	waitReplica(t, ctx, f.destB, output+readable, payload(readable))
	_, o.readable = readObject(t, ctx, f.destB, output+readable)
	observeDenied := func() {
		if _, found := readObject(t, ctx, f.destB, output+denied); found {
			o.beforeGrant = true
		}
	}
	for end := time.Now().Add(35 * time.Second); time.Now().Before(end); time.Sleep(time.Second) {
		observeDenied()
	}
	WaitOwnedBucketCheckpoint(t, ctx, group, pipe.ID)
	observeDenied()

	// Granting B the data is the only change to the denied object. Its arrival
	// attributes the earlier absence to the permission.
	s3Request(t, ctx, f.a, http.MethodPut, input+denied+"?acl", nil, aclAndData, http.StatusOK)
	requireDirectRead(denied)
	waitReplica(t, ctx, f.destB, output+denied, payload(denied))
	_, o.afterGrant = readObject(t, ctx, f.destB, output+denied)
	WaitOwnedBucketCheckpoint(t, ctx, group, pipe.ID)
	if err := group.Remove(ctx); err != nil {
		t.Fatal(err)
	}
	// Removing the policy stops later replication only.
	for _, path := range []string{denied, readable} {
		if got, found := readObject(t, ctx, f.destB, output+path); !found || !bytes.Equal(got, payload(path)) {
			t.Fatalf("removing the sync group changed the replica of %s: found=%t, %d bytes", path, found, len(got))
		}
	}
	symptoms, err := judgeUserMode(o)
	if err != nil {
		t.Fatal(err)
	}
	experiment.Report(t, "rgw_sync_policy_translation/"+network+"/ordinary_user_denial_grant", image, symptoms)
}
