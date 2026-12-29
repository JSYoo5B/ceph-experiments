package harness

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"maps"
	"net/http"
	"slices"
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

// OwnBuckets creates buckets with Lab.S3 and purges each created one with all
// its versions before the cluster shuts down. A bucket is a name or /name.
func (l *Lab) OwnBuckets(buckets ...string) {
	l.T.Helper()
	for _, bucket := range buckets {
		name := strings.TrimPrefix(bucket, "/")
		S3Require(l.T, S3Do(l.T, l.Ctx, l.S3, "s3", http.MethodPut, "/"+name, nil, nil), http.StatusOK)
		l.T.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			if _, err := l.Gateway.Admin(ctx, "bucket", "rm", "--bucket", name, "--purge-objects"); err != nil {
				l.T.Errorf("purge %s: %v", name, err)
			}
		})
	}
}

// startSetupGateway starts the gateway of setup.yaml with its storage classes.
func (l *Lab) startSetupGateway(setup GatewaySetup) {
	l.T.Helper()
	var material *rgw.TLSConfig
	if setup.TLS {
		material, l.roots = TLSCertificate(l.T)
	}
	l.Gateway = l.StartGateway(rgw.Config{TLS: material, SkipUserCreation: setup.NoUser})
	if len(setup.StorageClasses) > 0 {
		l.addStorageClasses(setup.StorageClasses)
	}
	l.S3 = l.S3Client(l.Gateway)
}

// addStorageClasses changes the default placement, restarts the gateway, which
// reads it at start, and requires that the zone has the classes.
func (l *Lab) addStorageClasses(classes map[string]StorageClassSetup) {
	l.T.Helper()
	const placement = "default-placement"
	t, ctx, gateway := l.T, l.Ctx, l.Gateway
	for _, name := range slices.Sorted(maps.Keys(classes)) {
		class, verb := classes[name], "modify"
		if class.Pool != "" {
			verb = "add"
			if _, err := l.Cluster.CreatePool(ctx, ceph.PoolConfig{Name: class.Pool, Application: "rgw"}); err != nil {
				t.Fatal(err)
			}
			RGWAdmin(t, ctx, gateway, "zonegroup", "placement", "add", "--placement-id", placement, "--storage-class", name)
		}
		args := []string{"zone", "placement", verb, "--placement-id", placement, "--storage-class", name}
		if class.Pool != "" {
			args = append(args, "--data-pool", class.Pool)
		}
		if class.Compression != "" {
			args = append(args, "--compression", class.Compression)
		}
		RGWAdmin(t, ctx, gateway, args...)
	}
	grace := 3 * time.Second
	if err := gateway.Stop(ctx, &grace); err != nil {
		t.Fatal(err)
	}
	if err := gateway.Start(ctx); err != nil {
		t.Fatal(err)
	}
	var zone struct {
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
	if err := json.Unmarshal(RGWAdmin(t, ctx, gateway, "zone", "get"), &zone); err != nil {
		t.Fatalf("zone get: %v", err)
	}
	for _, p := range zone.Placements {
		if p.Key != placement {
			continue
		}
		t.Logf("storage classes: %+v", p.Val.StorageClasses)
		standard := p.Val.StorageClasses["STANDARD"]
		if standard.DataPool == "" || standard.CompressionType != classes["STANDARD"].Compression {
			t.Fatalf("STANDARD is %+v, want %+v", standard, classes["STANDARD"])
		}
		for name, want := range classes {
			got := p.Val.StorageClasses[name]
			if want.Pool != "" && (got.DataPool != want.Pool || got.DataPool == standard.DataPool || got.CompressionType != want.Compression) {
				t.Fatalf("storage class %s is %+v, want %+v", name, got, want)
			}
		}
		return
	}
	t.Fatalf("the zone has no %s", placement)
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
