package sync_policy_translation_test

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	ceph "github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw/multisite"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw/placement"
	"github.com/testcontainers/testcontainers-go"
)

// syncFixture is a realm with one-way flow from zone source to zone
// destination, each on its own cluster, and two ordinary users.
type syncFixture struct {
	destination          *ceph.Container
	link                 *multisite.Fixture
	destinationPlacement *placement.Placement
	ownerA, ownerB       *rgw.User
	// Clients of each user at the source and at the destination.
	a, b, destA, destB harness.S3Client
	// bucketBody creates a bucket in the tiered placement.
	bucketBody []byte
}

// newSyncFixture starts the realm on the clusters of setup.yaml, gives both
// zones the tiered placement, permits the flow from source to destination and
// creates the users with their clients.
func newSyncFixture(lab *harness.Lab) *syncFixture {
	t, ctx := lab.T, lab.Ctx
	t.Helper()
	source, destination := lab.Sites[0], lab.Sites[1]
	link := lab.StartRealm(multisite.WithConfig(multisite.Config{Source: source.Cluster, Destination: destination.Cluster, Realm: "tc-sync-translation", SourceZone: "source", DestinationZone: "destination"}))
	// The gateways have created pools of their own.
	lab.WaitClean(source)
	lab.WaitClean(destination)
	inline := false
	placementConfig := placement.Config{Name: "tc-sync-tiered", IndexPool: "tc-sync-index", DataExtraPool: "tc-sync-extra", InlineData: &inline, StorageClasses: []placement.StorageClass{{Name: "STANDARD", DataPool: "tc-sync-standard"}, {Name: "STANDARD_IA", DataPool: "tc-sync-ia"}}}
	primaryPlacement, err := placement.Create(ctx, link.Source, placementConfig)
	if err != nil {
		t.Fatal(err)
	}
	secondaryPlacement, err := placement.Create(ctx, link.Destination, placementConfig)
	if err != nil {
		t.Fatal(err)
	}
	if err := primaryPlacement.Apply(ctx, link.Source); err != nil {
		t.Fatal(err)
	}
	if err := link.PullDestinationPeriod(ctx); err != nil {
		t.Fatal(err)
	}
	if err := secondaryPlacement.Reload(ctx, link.Destination); err != nil {
		t.Fatal(err)
	}
	global, err := link.CreateSyncGroup(ctx, multisite.SyncPolicyScope{}, multisite.SyncGroupConfig{ID: "permission", Status: multisite.SyncAllowed})
	if err != nil {
		t.Fatal(err)
	}
	if err := global.CreateFlow(ctx, multisite.SyncFlowConfig{SourceZone: "source", DestinationZone: "destination"}); err != nil {
		t.Fatal(err)
	}
	if err := global.CreatePipe(ctx, multisite.SyncPipeConfig{ID: "permit", SourceZones: []string{"source"}, DestinationZones: []string{"destination"}}); err != nil {
		t.Fatal(err)
	}
	if err := global.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := link.WaitSyncReady(ctx, "destination", "source"); err != nil {
		t.Fatal(err)
	}
	ownerA, err := link.Source.CreateUser(ctx, rgw.UserConfig{ID: "tc-sync-owner-a"})
	if err != nil {
		t.Fatal(err)
	}
	ownerB, err := link.Source.CreateUser(ctx, rgw.UserConfig{ID: "tc-sync-owner-b"})
	if err != nil {
		t.Fatal(err)
	}
	client := func(user *rgw.User, gateway *rgw.Gateway) harness.S3Client {
		access, secret, err := user.CreationKey().Credentials()
		if err != nil {
			t.Fatal(err)
		}
		c := lab.S3Client(gateway)
		c.AccessKey, c.SecretKey, c.Region = access, secret, link.Source.Region
		return c
	}
	bucketBody := []byte(`<CreateBucketConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><LocationConstraint>` + primaryPlacement.LocationConstraint + `</LocationConstraint></CreateBucketConfiguration>`)
	return &syncFixture{
		destination: destination.Cluster, link: link, destinationPlacement: secondaryPlacement, ownerA: ownerA, ownerB: ownerB,
		a: client(ownerA, link.Source), b: client(ownerB, link.Source),
		destA: client(ownerA, link.Destination), destB: client(ownerB, link.Destination),
		bucketBody: bucketBody,
	}
}

// s3Request sends one signed request, requires status want and returns the
// response body.
func s3Request(t *testing.T, ctx context.Context, c harness.S3Client, method, path string, data []byte, headers http.Header, want int) []byte {
	t.Helper()
	r := harness.S3Do(t, ctx, c, "s3", method, path, data, headers)
	harness.S3Require(t, r, want)
	return r.Body
}

// errUnavailable marks a read that got no usable answer: the request failed,
// timed out or was answered with a 5xx status.
var errUnavailable = errors.New("no usable answer")

// getObject returns the object at path, or false when S3 answers NoSuchKey.
// Any other answer is an error.
func getObject(ctx context.Context, c harness.S3Client, path string) ([]byte, bool, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Endpoint+path, nil)
	if err != nil {
		return nil, false, err
	}
	harness.S3Sign(request, c, nil, time.Now().UTC(), "s3")
	response, err := c.HTTP.Do(request)
	if err != nil {
		return nil, false, fmt.Errorf("%w: GET %s: %w", errUnavailable, path, err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, false, fmt.Errorf("%w: read the answer to GET %s: %w", errUnavailable, path, err)
	}
	code := harness.S3ErrorCode(body)
	switch {
	case response.StatusCode == http.StatusOK:
		return body, true, nil
	case response.StatusCode == http.StatusNotFound && code == "NoSuchKey":
		return nil, false, nil
	case response.StatusCode >= 500:
		return nil, false, fmt.Errorf("%w: GET %s: status %d code %s", errUnavailable, path, response.StatusCode, code)
	}
	return nil, false, fmt.Errorf("GET %s: status %d code %s", path, response.StatusCode, code)
}

// readObject returns the object at path, or false when S3 answers NoSuchKey.
// Any other outcome fails the test, so an observation that could not be made
// never counts as an absent object.
func readObject(t *testing.T, ctx context.Context, c harness.S3Client, path string) ([]byte, bool) {
	t.Helper()
	got, found, err := getObject(ctx, c, path)
	if err != nil {
		t.Fatal(err)
	}
	return got, found
}

// waitReplica polls for up to four minutes until path returns want. The caller
// reads the final state, because a missing replica can be a symptom.
func waitReplica(t *testing.T, ctx context.Context, c harness.S3Client, path string, want []byte) {
	t.Helper()
	unavailable, err := pollReplica(ctx, 4*time.Minute, time.Second, c, path, want)
	if unavailable != nil {
		t.Logf("last unavailable read while waiting for %s: %v", path, unavailable)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// pollReplica reads path until it returns want or bound ends. A gateway that is
// unavailable for a moment does not end the wait; unavailable is the last such
// read. An object with other bytes, a refused read and the end of ctx are
// errors.
func pollReplica(ctx context.Context, bound, interval time.Duration, c harness.S3Client, path string, want []byte) (unavailable, err error) {
	wait, cancel := context.WithTimeout(ctx, bound)
	defer cancel()
	for {
		got, found, err := getObject(wait, c, path)
		switch {
		case ctx.Err() != nil:
			return unavailable, ctx.Err()
		case wait.Err() != nil:
			return unavailable, nil
		case errors.Is(err, errUnavailable):
			unavailable = err
		case err != nil:
			return unavailable, err
		case found && !bytes.Equal(got, want):
			return unavailable, fmt.Errorf("unexpected bytes for %s", path)
		case found:
			return unavailable, nil
		}
		select {
		case <-wait.Done():
		case <-time.After(interval):
		}
	}
}

// replicaClass is the storage class the bucket listing gives key, or "" when
// the listing omits it.
func replicaClass(t *testing.T, ctx context.Context, client harness.S3Client, bucket, key string) string {
	t.Helper()
	var listing struct {
		Contents []struct{ Key, StorageClass string } `xml:"Contents"`
	}
	r := harness.S3Do(t, ctx, client, "s3", http.MethodGet, bucket+"?list-type=2", nil, nil)
	harness.S3Require(t, r, http.StatusOK)
	if err := xml.Unmarshal(r.Body, &listing); err != nil {
		t.Fatal(err)
	}
	for _, entry := range listing.Contents {
		if entry.Key == key {
			return entry.StorageClass
		}
	}
	return ""
}

func WaitRGWTranslationPolicyReady(t *testing.T, ctx context.Context, group *multisite.SyncGroup) {
	t.Helper()
	status, err := group.WaitBucketPolicyReady(ctx, "destination")
	if err != nil || !status.Imported || !status.PeriodImported || !status.PolicyImported || !status.BucketsImported || status.Bucket.ID == "" || len(status.Buckets) == 0 {
		t.Fatalf("wait owned bucket policy import: group=%s period=%s zone=%s/%s bucket=%s/%s:%s period_imported=%t policy_imported=%t buckets_imported=%t error=%v", group.ID(), status.PeriodID, status.Zone, status.ZoneID, status.Bucket.Tenant, status.Bucket.Name, status.Bucket.ID, status.PeriodImported, status.PolicyImported, status.BucketsImported, err)
	}
	t.Logf("owned bucket policy imported before writes: group=%s period=%s zone=%s/%s scope=%s/%s:%s referenced_buckets=%+v", group.ID(), status.PeriodID, status.Zone, status.ZoneID, status.Bucket.Tenant, status.Bucket.Name, status.Bucket.ID, status.Buckets)
}

func CleanupRGWTranslationSyncGroup(t *testing.T, group *multisite.SyncGroup) {
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if err := group.Remove(ctx); err != nil {
			t.Errorf("remove group: %v", err)
		}
	})
}

func WaitOwnedBucketCheckpoint(t *testing.T, ctx context.Context, group *multisite.SyncGroup, pipe string) multisite.BucketSyncStatus {
	t.Helper()
	started := time.Now()
	status, err := group.WaitBucketSyncReady(ctx, pipe, "source", "destination")
	if err != nil {
		t.Fatal(err)
	}
	if !status.CaughtUp || status.Shards <= 0 || status.BehindShards != 0 {
		t.Fatalf("selected native bucket checkpoint is incomplete: %+v", status)
	}
	t.Logf("native bucket checkpoint: elapsed=%s period=%s source=%s/%s:%s destination=%s/%s:%s state=%s shards=%d behind=%d", time.Since(started).Round(time.Millisecond), status.PeriodID, status.SourceBucket.Tenant, status.SourceBucket.Name, status.SourceBucket.ID, status.DestinationBucket.Tenant, status.DestinationBucket.Name, status.DestinationBucket.ID, status.State, status.Shards, status.BehindShards)
	return status
}

// poolPayload finds an object with exactly the given size and hash in a pool.
// RGW shadow object names are opaque, so it reads native objects with their
// actual locator and namespace and proves their full content, using a fixture
// smaller than one RGW stripe. An empty head or a merely nonempty pool is
// insufficient proof.
//
//go:embed pool_payload.py
var poolPayload string

func RGWPlacementPoolPayload(t *testing.T, ctx context.Context, control testcontainers.Container, pool, class string, payload []byte) {
	t.Helper()
	probeCtx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	expectedHash := harness.S3Hash(payload)
	data := []byte(harness.ExecOutput(t, probeCtx, control, "python3", "-c", poolPayload, pool, strconv.Itoa(len(payload)), expectedHash))
	var proof struct {
		Pool, Object, SHA256 string
		Size                 int
	}
	if json.Unmarshal(data, &proof) != nil || proof.Pool != pool || proof.Object == "" || proof.Size != len(payload) || proof.SHA256 != expectedHash {
		t.Fatalf("native %s data pool %s did not contain the exact S3 payload: %s", class, pool, data)
	}
	t.Logf("native %s data pool %s contains %d payload bytes SHA256=%s in object %s", class, pool, proof.Size, proof.SHA256, proof.Object)
}
