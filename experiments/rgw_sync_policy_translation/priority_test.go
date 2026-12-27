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
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw/placement"
)

// runPriority reports whether two pipes with the same prefix and overlapping
// tags resolve by priority.
func runPriority(t *testing.T, ctx context.Context, f *syncFixture, image, network string) {
	const input, output, other = "/tc-sync-input", "/tc-sync-output", "/tc-sync-other"
	request := func(c harness.S3HTTPClient, method, path string, data []byte, headers http.Header, want int) {
		t.Helper()
		s3Request(t, ctx, c, method, path, data, headers, want)
	}
	for _, bucket := range []string{input, other} {
		request(f.a, http.MethodPut, bucket, f.bucketBody, nil, http.StatusOK)
	}
	request(f.b, http.MethodPut, output, f.bucketBody, nil, http.StatusOK)
	selected, err := f.link.CreateSyncGroup(ctx, multisite.SyncPolicyScope{Bucket: strings.TrimPrefix(input, "/")}, multisite.SyncGroupConfig{ID: "translation", Status: multisite.SyncEnabled})
	if err != nil {
		t.Fatal(err)
	}
	CleanupRGWTranslationSyncGroup(t, selected)
	base := multisite.SyncPipeConfig{SourceZones: []string{"source"}, DestinationZones: []string{"destination"}, SourceBucket: &multisite.SyncBucketSelector{Name: strings.TrimPrefix(input, "/")}, DestinationBucket: &multisite.SyncBucketSelector{Name: strings.TrimPrefix(output, "/")}, Prefix: "published/", DestinationOwner: f.ownerB, DestinationPlacements: map[string]*placement.Placement{"destination": f.destinationPlacement}}
	low := base
	low.ID = "low-standard"
	low.Priority = 1
	low.Tags = []multisite.SyncObjectTag{{Key: "color", Value: "blue"}}
	low.DestinationStorageClass = "STANDARD"
	if err := selected.CreatePipe(ctx, low); err != nil {
		t.Fatal(err)
	}
	high := base
	high.ID = "high-ia"
	high.Priority = 7
	high.Tags = []multisite.SyncObjectTag{{Key: "color", Value: "red"}, {Key: "color", Value: "blue"}}
	high.DestinationStorageClass = "STANDARD_IA"
	if err := selected.CreatePipe(ctx, high); err != nil {
		t.Fatal(err)
	}
	WaitRGWTranslationPolicyReady(t, ctx, selected)
	putTagged := func(c harness.S3HTTPClient, path, color string, payload []byte) {
		var headers http.Header
		if color != "" {
			headers = http.Header{"X-Amz-Tagging": []string{"color=" + color}}
		}
		request(c, http.MethodPut, path, payload, headers, http.StatusOK)
	}
	payload := func(path string) []byte { return bytes.Repeat([]byte("translated "+path+"\n"), 2048) }
	for _, object := range []struct{ path, color string }{{input + "/published/blue", "blue"}, {input + "/published/red", "red"}, {input + "/published/green", "green"}, {input + "/published/untagged", ""}, {input + "/private/blue", "blue"}, {other + "/published/from-other-bucket", "blue"}} {
		putTagged(f.a, object.path, object.color, payload(object.path))
	}
	if _, err := f.link.WaitSyncReady(ctx, "destination"); err != nil {
		t.Fatal(err)
	}

	blue, red := "/published/blue", "/published/red"
	waitReplica(t, ctx, f.destB, output+blue, payload(input+blue))
	waitReplica(t, ctx, f.destB, output+red, payload(input+red))
	WaitOwnedBucketCheckpoint(t, ctx, selected, high.ID)

	inspect := func(path string, want []byte) replica {
		got, found := readObject(t, ctx, f.destB, output+path)
		if !found {
			return replica{missing: true}
		}
		class := replicaClass(t, ctx, f.destB, output, strings.TrimPrefix(path, "/"))
		pool := map[string]string{"STANDARD": "tc-sync-standard", "STANDARD_IA": "tc-sync-ia"}[class]
		if pool == "" {
			t.Fatalf("missing or unknown class %q for %s", class, path)
		}
		RGWPlacementPoolPayload(t, ctx, f.destination, pool, class, got)
		return replica{class: class, changed: !bytes.Equal(got, want)}
	}
	o := priorityObservation{blue: inspect(blue, payload(input+blue)), red: inspect(red, payload(input+red))}
	request(f.destA, http.MethodGet, output+blue, nil, nil, http.StatusForbidden)
	putTagged(f.destB, output+"/published/reverse", "blue", payload(output+"/published/reverse"))
	excluded := []string{"/published/green", "/published/untagged", "/private/blue", "/published/from-other-bucket", "/published/reverse"}
	seen := map[string]bool{}
	checkExcluded := func() {
		for _, path := range excluded {
			c := f.destB
			if path == "/published/reverse" {
				c = f.b
			}
			if _, found := readObject(t, ctx, c, output+path); found && !seen[path] {
				seen[path] = true
				o.excluded = append(o.excluded, path)
			}
		}
	}
	for end := time.Now().Add(35 * time.Second); time.Now().Before(end); {
		checkExcluded()
		time.Sleep(time.Second)
	}
	WaitOwnedBucketCheckpoint(t, ctx, selected, high.ID)
	checkExcluded()
	if err := selected.RemovePipe(ctx, high.ID); err != nil {
		t.Fatal(err)
	}
	WaitRGWTranslationPolicyReady(t, ctx, selected)
	fallback := bytes.Repeat([]byte("new write after priority pipe removal\n"), 2048)
	const next = "/published/fallback"
	putTagged(f.a, input+next, "blue", fallback)
	waitReplica(t, ctx, f.destB, output+next, fallback)
	WaitOwnedBucketCheckpoint(t, ctx, selected, low.ID)
	o.fallback = inspect(next, fallback)
	o.afterBlue = inspect(blue, payload(input+blue))
	o.afterRed = inspect(red, payload(input+red))
	if err := selected.Remove(ctx); err != nil {
		t.Fatal(err)
	}
	symptoms, err := judgePriority(o)
	if err != nil {
		t.Fatal(err)
	}
	experiment.Report(t, "rgw_sync_policy_translation/"+network+"/priority_tags_owner_class", image, symptoms)
}
