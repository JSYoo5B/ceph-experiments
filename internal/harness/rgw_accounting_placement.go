package harness

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	ceph "github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
)

// RGWColdPlacement adds COLD on a separate pool, restarts the gateway
// and returns its new endpoint after verifying both class mappings.
func RGWColdPlacement(t *testing.T, ctx context.Context, cluster *ceph.Container, gateway *rgw.Gateway, pool, standardCompression string) string {
	const placement = "default-placement"
	admin := func(args ...string) []byte {
		t.Helper()
		return RGWBackendAdmin(t, ctx, gateway, args...)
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
