package rgw_sync_policy_translation_test

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"strconv"

	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	ceph "github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw/multisite"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw/placement"
	"github.com/testcontainers/testcontainers-go"
)

func TestMultiClusterRGWSyncTranslationFiltering(t *testing.T) {
	image := experiment.Image(t)
	runPriority(t, image, "bridge")
}

func TestHostNetworkMultiClusterRGWSyncTranslationFiltering(t *testing.T) {
	image := experiment.Image(t)
	runPriority(t, image, "host", ceph.WithHostNetwork())
}

func runPriority(t *testing.T, image, network string, opts ...testcontainers.ContainerCustomizer) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Minute)
	defer cancel()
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
	client := func(t *testing.T, user *rgw.User, endpoint string) harness.S3HTTPClient {
		t.Helper()
		access, secret, err := user.CreationKey().Credentials()
		if err != nil {
			t.Fatal(err)
		}
		return harness.S3HTTPClient{Endpoint: endpoint, AccessKey: access, SecretKey: secret, Region: link.Source.Region, HTTP: &http.Client{Timeout: 15 * time.Second}}
	}
	a, b := client(t, ownerA, sourceEndpoint), client(t, ownerB, sourceEndpoint)
	destA, destB := client(t, ownerA, destEndpoint), client(t, ownerB, destEndpoint)
	body := []byte(`<CreateBucketConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><LocationConstraint>` + primaryPlacement.LocationConstraint + `</LocationConstraint></CreateBucketConfiguration>`)

	request := func(c harness.S3HTTPClient, method, path string, data []byte, headers http.Header, want int) []byte {
		t.Helper()
		r := harness.RGWBackendSigned(t, ctx, c, "s3", method, path, data, headers)
		harness.RGWBackendRequire(t, r, want)
		return r.Body
	}
	const input, output, other = "/tc-sync-input", "/tc-sync-output", "/tc-sync-other"
	for _, bucket := range []string{input, other} {
		request(a, http.MethodPut, bucket, body, nil, http.StatusOK)
	}
	request(b, http.MethodPut, output, body, nil, http.StatusOK)
	selected, err := link.CreateSyncGroup(ctx, multisite.SyncPolicyScope{Bucket: strings.TrimPrefix(input, "/")}, multisite.SyncGroupConfig{ID: "translation", Status: multisite.SyncEnabled})
	if err != nil {
		t.Fatal(err)
	}
	CleanupRGWTranslationSyncGroup(t, selected)
	base := multisite.SyncPipeConfig{SourceZones: []string{"source"}, DestinationZones: []string{"destination"}, SourceBucket: &multisite.SyncBucketSelector{Name: strings.TrimPrefix(input, "/")}, DestinationBucket: &multisite.SyncBucketSelector{Name: strings.TrimPrefix(output, "/")}, Prefix: "published/", DestinationOwner: ownerB, DestinationPlacements: map[string]*placement.Placement{"destination": secondaryPlacement}}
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
		putTagged(a, object.path, object.color, payload(object.path))
	}
	if _, err := link.WaitSyncReady(ctx, "destination"); err != nil {
		t.Fatal(err)
	}

	blue, red := "/published/blue", "/published/red"
	waitReplica(t, ctx, destB, output+blue, payload(input+blue))
	waitReplica(t, ctx, destB, output+red, payload(input+red))
	WaitOwnedBucketCheckpoint(t, ctx, selected, high.ID)

	inspect := func(path string, want []byte) replica {
		got, found := readObject(t, ctx, destB, output+path)
		if !found {
			return replica{missing: true}
		}
		class := replicaClass(t, ctx, destB, output, strings.TrimPrefix(path, "/"))
		pool := map[string]string{"STANDARD": "tc-sync-standard", "STANDARD_IA": "tc-sync-ia"}[class]
		if pool == "" {
			t.Fatalf("missing or unknown class %q for %s", class, path)
		}
		RGWPlacementPoolPayload(t, ctx, destination, pool, class, got)
		return replica{class: class, changed: !bytes.Equal(got, want)}
	}
	o := observation{blue: inspect(blue, payload(input+blue)), red: inspect(red, payload(input+red))}
	request(destA, http.MethodGet, output+blue, nil, nil, http.StatusForbidden)
	putTagged(destB, output+"/published/reverse", "blue", payload(output+"/published/reverse"))
	excluded := []string{"/published/green", "/published/untagged", "/private/blue", "/published/from-other-bucket", "/published/reverse"}
	seen := map[string]bool{}
	checkExcluded := func() {
		for _, path := range excluded {
			c := destB
			if path == "/published/reverse" {
				c = b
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
	putTagged(a, input+next, "blue", fallback)
	waitReplica(t, ctx, destB, output+next, fallback)
	WaitOwnedBucketCheckpoint(t, ctx, selected, low.ID)
	o.fallback = inspect(next, fallback)
	o.afterBlue = inspect(blue, payload(input+blue))
	o.afterRed = inspect(red, payload(input+red))
	if err := selected.Remove(ctx); err != nil {
		t.Fatal(err)
	}
	symptoms, err := judge(o)
	if err != nil {
		t.Fatal(err)
	}
	experiment.Report(t, "rgw_sync_policy_translation/"+network+"/priority_tags_owner_class", image, symptoms)
}

func readObject(t *testing.T, ctx context.Context, c harness.S3HTTPClient, path string) ([]byte, bool) {
	t.Helper()
	r := harness.RGWBackendSigned(t, ctx, c, "s3", http.MethodGet, path, nil, nil)
	if r.Code == http.StatusNotFound && harness.RGWBackendErrorCode(r.Body) == "NoSuchKey" {
		return nil, false
	}
	harness.RGWBackendRequire(t, r, http.StatusOK)
	return r.Body, true
}

func waitReplica(t *testing.T, ctx context.Context, c harness.S3HTTPClient, path string, want []byte) {
	t.Helper()
	for end := time.Now().Add(4 * time.Minute); ; {
		got, found := readObject(t, ctx, c, path)
		if found {
			if !bytes.Equal(got, want) {
				t.Fatalf("unexpected bytes for %s", path)
			}
			return
		}
		if time.Now().After(end) {
			return
		}
		time.Sleep(time.Second)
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
	t.Logf("native bucket checkpoint after exact bytes: elapsed=%s period=%s source=%s/%s:%s destination=%s/%s:%s state=%s shards=%d behind=%d", time.Since(started).Round(time.Millisecond), status.PeriodID, status.SourceBucket.Tenant, status.SourceBucket.Name, status.SourceBucket.ID, status.DestinationBucket.Tenant, status.DestinationBucket.Name, status.DestinationBucket.ID, status.State, status.Shards, status.BehindShards)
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
