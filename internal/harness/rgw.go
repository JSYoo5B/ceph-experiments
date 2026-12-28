package harness

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
)

// RGWAdmin runs an administrative command in the gateway's zone.
func RGWAdmin(t *testing.T, ctx context.Context, gateway *rgw.Gateway, args ...string) []byte {
	t.Helper()
	result, err := gateway.Admin(ctx, args...)
	if err != nil {
		// Only command/subcommand are safe: later arguments can be role
		// policies or secret keys. Native output remains redacted by Admin.
		t.Fatalf("RGW backend native %s: %v", strings.Join(args[:min(2, len(args))], " "), err)
	}
	return result
}

// RGWColdPlacement adds COLD on a separate pool, restarts the gateway
// and returns its new endpoint after verifying both class mappings.
func RGWColdPlacement(t *testing.T, ctx context.Context, cluster *ceph.Container, gateway *rgw.Gateway, pool, standardCompression string) string {
	const placement = "default-placement"
	admin := func(args ...string) []byte {
		t.Helper()
		return RGWAdmin(t, ctx, gateway, args...)
	}
	t.Helper()
	if _, err := cluster.CreatePool(ctx, ceph.PoolConfig{Name: pool, Application: "rgw"}); err != nil {
		t.Fatal(err)
	}
	// Admin runs in the gateway's own zone and zonegroup scope.
	admin("zonegroup", "placement", "add", "--placement-id", placement, "--storage-class", "COLD")
	admin("zone", "placement", "add", "--placement-id", placement, "--storage-class", "COLD", "--data-pool", pool)
	if standardCompression != "" {
		admin("zone", "placement", "modify", "--placement-id", placement, "--storage-class", "STANDARD", "--compression", standardCompression)
	}

	grace := 3 * time.Second
	if err := gateway.Stop(ctx, &grace); err != nil {
		t.Fatal(err)
	}
	if err := gateway.Start(ctx); err != nil {
		t.Fatal(err)
	}
	endpoint, err := gateway.S3Endpoint(ctx)
	if err != nil {
		t.Fatal(err)
	}

	var readBack struct {
		Name       string `json:"name"`
		Placements []struct {
			Key string `json:"key"`
			Val struct {
				StorageClasses map[string]struct {
					DataPool        string `json:"data_pool"`
					CompressionType string `json:"compression_type"`
				} `json:"storage_classes"`
			} `json:"val"`
		} `json:"placement_pools"`
	}
	if err := json.Unmarshal(admin("zone", "get"), &readBack); err != nil {
		t.Fatalf("zone get: %v", err)
	}
	for _, p := range readBack.Placements {
		if p.Key != placement {
			continue
		}
		standard, cold := p.Val.StorageClasses["STANDARD"], p.Val.StorageClasses["COLD"]
		t.Logf("zone=%s placement=%s STANDARD=%+v COLD=%+v", readBack.Name, p.Key, standard, cold)
		if standard.DataPool != "" && standard.DataPool != pool && standard.CompressionType == standardCompression && cold.DataPool == pool && cold.CompressionType == "" {
			return endpoint
		}
	}
	t.Fatalf("invalid placement for COLD pool %s and STANDARD compression %q", pool, standardCompression)
	return ""
}

// RGWVersionBuckets starts a gateway and purges each owned bucket with all
// its versions before the cluster shuts down.
func RGWVersionBuckets(t *testing.T, ctx context.Context, cluster *ceph.Container, buckets ...string) (*rgw.Gateway, S3Client) {
	t.Helper()
	gateway, err := rgw.Start(ctx, cluster, rgw.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("gateway: %s", ExecOutput(t, ctx, gateway, "radosgw", "--version"))
	endpoint, err := gateway.S3Endpoint(ctx)
	if err != nil {
		t.Fatal(err)
	}
	client := S3Client{Endpoint: endpoint, Region: gateway.Region, AccessKey: gateway.AccessKey, SecretKey: gateway.SecretKey, HTTP: &http.Client{Timeout: 30 * time.Second}}
	purge := func(created []string) {
		for _, bucket := range created {
			clean, cancel := context.WithTimeout(context.Background(), time.Minute)
			_, err := gateway.Admin(clean, "bucket", "rm", "--bucket", strings.TrimPrefix(bucket, "/"), "--purge-objects")
			cancel()
			if err != nil {
				t.Errorf("purge %s: %v", bucket, err)
			}
		}
	}
	if err := S3OwnBuckets(t, S3BucketCreator(t, ctx, client), purge, buckets...); err != nil {
		t.Fatal(err)
	}
	return gateway, client
}

// RGWSetVersioning changes versioning and checks the state returned by S3.
func RGWSetVersioning(t *testing.T, ctx context.Context, client S3Client, bucket, status string) {
	t.Helper()
	path := "/" + strings.TrimPrefix(bucket, "/") + "?versioning"
	body := []byte("<VersioningConfiguration><Status>" + status + "</Status></VersioningConfiguration>")
	S3Require(t, S3Do(t, ctx, client, "s3", http.MethodPut, path, body, nil), http.StatusOK)
	r := S3Do(t, ctx, client, "s3", http.MethodGet, path, nil, nil)
	S3Require(t, r, http.StatusOK)
	var state struct{ Status string }
	if err := xml.Unmarshal(r.Body, &state); err != nil || state.Status != status {
		t.Fatalf("%s versioning %q, want %q (%v)", bucket, state.Status, status, err)
	}
}
