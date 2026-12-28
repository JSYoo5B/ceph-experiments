package harness

import (
	"context"
	"crypto/x509"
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

// OwnBuckets creates buckets with Lab.S3 and purges the created ones with all
// their versions before the cluster shuts down. A bucket is a name or /name.
func (l *Lab) OwnBuckets(buckets ...string) {
	l.T.Helper()
	purge := func(created []string) {
		for _, bucket := range created {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			_, err := l.Gateway.Admin(ctx, "bucket", "rm", "--bucket", strings.TrimPrefix(bucket, "/"), "--purge-objects")
			cancel()
			if err != nil {
				l.T.Errorf("purge %s: %v", bucket, err)
			}
		}
	}
	if err := S3OwnBuckets(l.T, S3BucketCreator(l.T, l.Ctx, l.S3), purge, buckets...); err != nil {
		l.T.Fatal(err)
	}
}

// AddColdPlacement adds the storage class COLD on a separate pool, restarts the
// gateway and verifies both class mappings. It renews Lab.S3, because the
// restarted gateway has a new endpoint.
func (l *Lab) AddColdPlacement(pool, standardCompression string) {
	l.T.Helper()
	const placement = "default-placement"
	t, ctx, gateway := l.T, l.Ctx, l.Gateway
	admin := func(args ...string) []byte {
		t.Helper()
		return RGWAdmin(t, ctx, gateway, args...)
	}
	if _, err := l.Cluster.CreatePool(ctx, ceph.PoolConfig{Name: pool, Application: "rgw"}); err != nil {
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
	l.S3 = l.S3Client(gateway)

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
			return
		}
	}
	t.Fatalf("invalid placement for COLD pool %s and STANDARD compression %q", pool, standardCompression)
}

// TLSClient is S3Client for the HTTPS endpoint of a gateway that the experiment
// started with a certificate of its own. It trusts only roots.
func (l *Lab) TLSClient(g *rgw.Gateway, roots *x509.CertPool) S3Client {
	l.T.Helper()
	if roots == nil {
		l.T.Fatal("no roots for the HTTPS endpoint")
	}
	return l.s3Client(g, roots)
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
