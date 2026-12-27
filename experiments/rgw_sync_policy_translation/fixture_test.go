package rgw_sync_policy_translation_test

import (
	"bytes"
	"context"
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
	a, b, destA, destB harness.S3HTTPClient
	// bucketBody creates a bucket in the tiered placement.
	bucketBody []byte
}

// newSyncFixture runs both clusters, both gateways and all clients on image.
func newSyncFixture(t *testing.T, ctx context.Context, image string, opts ...testcontainers.ContainerCustomizer) *syncFixture {
	t.Helper()
	clusterOpts := append(append([]testcontainers.ContainerCustomizer(nil), opts...), harness.FunctionalOSDConfig(t), ceph.WithClusterConfig(ceph.ClusterConfig{}.WithOSDCount(1)))
	source, _ := harness.NewSingleImageCluster(t, ceph.Run, image, clusterOpts...)
	destination, _ := harness.NewSingleImageCluster(t, ceph.Run, image, clusterOpts...)
	link, err := multisite.Run(ctx, image, multisite.WithConfig(multisite.Config{Source: source, Destination: destination, Realm: "tc-sync-translation", SourceZone: "source", DestinationZone: "destination"}))
	if link != nil {
		t.Cleanup(func() {
			if t.Failed() {
				for _, name := range []string{"source", "destination"} {
					inspect, stop := context.WithTimeout(context.Background(), 35*time.Second)
					state, statusErr := link.SyncStatus(inspect, name)
					stop()
					t.Logf("sync translation diagnostic zone=%s status=%+v error=%v", name, state, statusErr)
				}
			}
			cleanup, stop := context.WithTimeout(context.Background(), 3*time.Minute)
			defer stop()
			if err := link.Terminate(cleanup); err != nil {
				t.Errorf("terminate translation fixture: %v", err)
			}
		})
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, cluster := range []*ceph.Container{source, destination} {
		for _, pool := range []string{"tc-sync-index", "tc-sync-extra", "tc-sync-standard", "tc-sync-ia"} {
			if _, err := cluster.CreatePool(ctx, ceph.PoolConfig{Name: pool, PGNum: 1, Application: "rgw"}); err != nil {
				t.Fatal(err)
			}
		}
		observer, err := ceph.Observe(cluster)
		if err != nil {
			t.Fatal(err)
		}
		if err := observer.WaitForClean(ctx); err != nil {
			t.Fatal(err)
		}
	}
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
	sourceEndpoint, err := link.Source.S3Endpoint(ctx)
	if err != nil {
		t.Fatal(err)
	}
	destEndpoint, err := link.Destination.S3Endpoint(ctx)
	if err != nil {
		t.Fatal(err)
	}
	client := func(user *rgw.User, endpoint string) harness.S3HTTPClient {
		access, secret, err := user.CreationKey().Credentials()
		if err != nil {
			t.Fatal(err)
		}
		return harness.S3HTTPClient{Endpoint: endpoint, AccessKey: access, SecretKey: secret, Region: link.Source.Region, HTTP: &http.Client{Timeout: 15 * time.Second}}
	}
	bucketBody := []byte(`<CreateBucketConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><LocationConstraint>` + primaryPlacement.LocationConstraint + `</LocationConstraint></CreateBucketConfiguration>`)
	return &syncFixture{
		destination: destination, link: link, destinationPlacement: secondaryPlacement, ownerA: ownerA, ownerB: ownerB,
		a: client(ownerA, sourceEndpoint), b: client(ownerB, sourceEndpoint),
		destA: client(ownerA, destEndpoint), destB: client(ownerB, destEndpoint),
		bucketBody: bucketBody,
	}
}

// s3Request sends one signed request, requires status want and returns the
// response body.
func s3Request(t *testing.T, ctx context.Context, c harness.S3HTTPClient, method, path string, data []byte, headers http.Header, want int) []byte {
	t.Helper()
	r := harness.RGWBackendSigned(t, ctx, c, "s3", method, path, data, headers)
	harness.RGWBackendRequire(t, r, want)
	return r.Body
}

// errUnavailable marks a read that got no usable answer: the request failed,
// timed out or was answered with a 5xx status.
var errUnavailable = errors.New("no usable answer")

// getObject returns the object at path, or false when S3 answers NoSuchKey.
// Any other answer is an error.
func getObject(ctx context.Context, c harness.S3HTTPClient, path string) ([]byte, bool, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Endpoint+path, nil)
	if err != nil {
		return nil, false, err
	}
	harness.S3FeatureSign(request, c, nil, time.Now().UTC(), "s3")
	response, err := c.HTTP.Do(request)
	if err != nil {
		return nil, false, fmt.Errorf("%w: GET %s: %w", errUnavailable, path, err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, false, fmt.Errorf("%w: read the answer to GET %s: %w", errUnavailable, path, err)
	}
	code := harness.RGWBackendErrorCode(body)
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
func readObject(t *testing.T, ctx context.Context, c harness.S3HTTPClient, path string) ([]byte, bool) {
	t.Helper()
	got, found, err := getObject(ctx, c, path)
	if err != nil {
		t.Fatal(err)
	}
	return got, found
}

// waitReplica polls for up to four minutes until path returns want. The caller
// reads the final state, because a missing replica can be a symptom.
func waitReplica(t *testing.T, ctx context.Context, c harness.S3HTTPClient, path string, want []byte) {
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
func pollReplica(ctx context.Context, bound, interval time.Duration, c harness.S3HTTPClient, path string, want []byte) (unavailable, err error) {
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
func replicaClass(t *testing.T, ctx context.Context, client harness.S3HTTPClient, bucket, key string) string {
	t.Helper()
	var listing struct {
		Contents []struct{ Key, StorageClass string } `xml:"Contents"`
	}
	r := harness.RGWBackendSigned(t, ctx, client, "s3", http.MethodGet, bucket+"?list-type=2", nil, nil)
	harness.RGWBackendRequire(t, r, http.StatusOK)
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

func RGWPlacementPoolPayload(t *testing.T, ctx context.Context, control testcontainers.Container, pool, class string, payload []byte) {
	t.Helper()
	probeCtx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	expectedHash := harness.S3Hash(payload)
	data := []byte(harness.ExecOutput(t, probeCtx, control, "python3", "-c", rgwPlacementPoolPayloadScript, pool, strconv.Itoa(len(payload)), expectedHash))
	var proof struct {
		Pool, Object, SHA256 string
		Size                 int
	}
	if json.Unmarshal(data, &proof) != nil || proof.Pool != pool || proof.Object == "" || proof.Size != len(payload) || proof.SHA256 != expectedHash {
		t.Fatalf("native %s data pool %s did not contain the exact S3 payload: %s", class, pool, data)
	}
	t.Logf("native %s data pool %s contains %d payload bytes SHA256=%s in object %s", class, pool, proof.Size, proof.SHA256, proof.Object)
}

// RGW shadow object names are opaque. Read native objects with their actual
// locator/namespace and prove their full content, using a fixture smaller than
// one RGW stripe. An empty head or a merely nonempty pool is insufficient proof.
const rgwPlacementPoolPayloadScript = `import hashlib, json, os, rados, sys, threading
pool, size, expected_hash = sys.argv[1:]
size = int(size)
assert 0 < size < 4 * 1024 * 1024, 'fixture must fit in one native RGW stripe'
deadline = threading.Timer(45, lambda: os._exit(124))
deadline.daemon = True
deadline.start()
match = None
observed = []
with rados.Rados(conffile='/etc/ceph/ceph.conf', name='client.admin',
                 conf={'rados_mon_op_timeout': '15', 'rados_osd_op_timeout': '15'}) as cluster:
    with cluster.open_ioctx(pool) as io:
        for index, obj in enumerate(io.list_objects()):
            assert index < 32, 'unexpected object count in fresh placement data pool'
            native_size, _ = obj.stat()
            observed.append({'object': obj.key, 'size': native_size})
            if native_size != size:
                continue
            data = obj.read(size + 1)
            actual_hash = hashlib.sha256(data).hexdigest()
            if len(data) == size and actual_hash == expected_hash:
                match = {'pool': pool, 'object': obj.key, 'size': len(data), 'sha256': actual_hash}
                break
assert match is not None, 'exact S3 payload absent from actual pool: ' + json.dumps(observed)
deadline.cancel()
print(json.dumps(match, sort_keys=True))
`
